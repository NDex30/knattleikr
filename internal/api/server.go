package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/NDex30/knattleikr/internal/golf"
	"github.com/NDex30/knattleikr/internal/gps"
	"github.com/NDex30/knattleikr/internal/navitas"
	"github.com/NDex30/knattleikr/internal/osm"
	"github.com/NDex30/knattleikr/internal/store"
	"github.com/NDex30/knattleikr/internal/system"
	"github.com/NDex30/knattleikr/internal/tiles"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Server wires HTTP REST, tile proxy, course/session management, WebSocket stream, and static frontend routes.
type Server struct {
	gps           gps.Provider
	sim           *gps.SimProvider // non-nil only when running in sim mode
	tiles         *tiles.Proxy
	prefetch      *tiles.Prefetcher
	courses       *store.CourseStore
	osm           *osm.Client
	session       *golf.Session
	cart          navitas.Manager
	defaultSource tiles.Source
	version       string
	webFS                 fs.FS
	logger                *slog.Logger
	handler               http.Handler
	canPowerOffFn         func() bool
	powerOffCheckFn       func() error
	powerOffFn            func() error
	powerOffDelay         time.Duration
	canHotspotUpdateFn    func() bool
	hotspotUpdateCheckFn  func() error
	hotspotUpdateStartFn  func() error
	hotspotUpdateStatusFn func() system.HotspotUpdateStatus

	notifyMu sync.Mutex
	notifyCh chan struct{} // closed and replaced whenever session state changes
}

type TileSourceInfo struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	MinZoom     int    `json:"minZoom"`
	MaxZoom     int    `json:"maxZoom"`
	Attribution string `json:"attribution"`
	LocalOnly   bool   `json:"localOnly"`
}

type StreamMessage struct {
	Type    string             `json:"type"`
	Version string             `json:"version,omitempty"`
	Mode    string             `json:"mode"`
	Offline bool               `json:"offline"`
	Fix     gps.Fix            `json:"fix"`
	Play    *golf.PlayState    `json:"play,omitempty"`
	Cart    *navitas.Telemetry `json:"cart,omitempty"`
}

type HealthResponse struct {
	Status           string                     `json:"status"`
	Version          string                     `json:"version,omitempty"`
	GPSMode          string                     `json:"gpsMode"`
	Offline          bool                       `json:"offline"`
	CanPowerOff      bool                       `json:"canPowerOff"`
	CanHotspotUpdate bool                       `json:"canHotspotUpdate"`
	HotspotUpdate    system.HotspotUpdateStatus `json:"hotspotUpdate"`
	CachedTiles      int64                      `json:"cachedTiles"`
	TileSource       TileSourceInfo             `json:"tileSource"`
	TileSources      []TileSourceInfo           `json:"tileSources"`
	Thermal          system.ThermalStatus       `json:"thermal"`
	Fix              gps.Fix                    `json:"fix"`
}

type PrefetchRequest struct {
	Source  string `json:"source,omitempty"`
	MinZoom int    `json:"minZoom,omitempty"`
	MaxZoom int    `json:"maxZoom,omitempty"`
}

type SimFixRequest struct {
	Lat        float64  `json:"lat"`
	Lon        float64  `json:"lon"`
	HeadingDeg *float64 `json:"headingDeg,omitempty"`
	SpeedMps   float64  `json:"speedMps,omitempty"`
}

type ImportCourseRequest struct {
	OSMType   string     `json:"osmType"`
	OSMID     int64      `json:"osmId"`
	Name      string     `json:"name,omitempty"`
	BBox      *golf.BBox `json:"bbox,omitempty"`
	JumpToTee bool       `json:"jumpToTee"`
}

type SelectCourseRequest struct {
	CourseID  string `json:"courseId"`
	JumpToTee bool   `json:"jumpToTee"`
}

type SelectHoleRequest struct {
	Hole      int  `json:"hole"`
	JumpToTee bool `json:"jumpToTee"`
}

type SelectLayoutRequest struct {
	LayoutID  string `json:"layoutId"`
	JumpToTee bool   `json:"jumpToTee"`
}

func NewServer(
	provider gps.Provider,
	tileProxy *tiles.Proxy,
	courseStore *store.CourseStore,
	osmClient *osm.Client,
	session *golf.Session,
	defaultTileSource string,
	webFS fs.FS,
	logger *slog.Logger,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if session == nil {
		session = golf.NewSession()
	}
	sim, _ := provider.(*gps.SimProvider)

	src, ok := tileProxy.Source(defaultTileSource)
	if !ok {
		src, _ = tileProxy.Source("esri")
	}

	s := &Server{
		gps:           provider,
		sim:           sim,
		tiles:         tileProxy,
		prefetch:      tiles.NewPrefetcher(tileProxy, 4),
		courses:       courseStore,
		osm:           osmClient,
		session:       session,
		defaultSource:         src,
		webFS:                 webFS,
		logger:                logger,
		canPowerOffFn:         func() bool { return sim == nil && system.CanPowerOff() },
		powerOffCheckFn:       system.CheckPowerOffPermission,
		powerOffFn:            system.PowerOff,
		powerOffDelay:         350 * time.Millisecond,
		canHotspotUpdateFn:    func() bool { return sim == nil && system.CanPowerOff() },
		hotspotUpdateCheckFn:  system.CheckHotspotUpdatePermission,
		hotspotUpdateStartFn:  system.StartHotspotUpdate,
		hotspotUpdateStatusFn: func() system.HotspotUpdateStatus { return system.ReadHotspotUpdateStatus("") },
		notifyCh:              make(chan struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("POST /api/v1/system/poweroff", s.handlePowerOff)
	mux.HandleFunc("POST /api/v1/system/hotspot-update", s.handleHotspotUpdate)
	mux.HandleFunc("GET /api/v1/tiles/{source}/{z}/{x}/{y}", s.handleTile)
	mux.HandleFunc("GET /api/v1/stream", s.handleStream)
	mux.HandleFunc("GET /api/v1/telemetry", s.handleTelemetry)
	mux.HandleFunc("POST /api/v1/dev/sim-fix", s.handleSimFix)

	mux.HandleFunc("GET /api/v1/courses", s.handleListCourses)
	mux.HandleFunc("GET /api/v1/courses/nearby", s.handleNearbyCourses)
	mux.HandleFunc("POST /api/v1/courses/import", s.handleImportCourse)
	mux.HandleFunc("GET /api/v1/courses/active", s.handleActiveCourse)
	mux.HandleFunc("DELETE /api/v1/courses/{id}", s.handleDeleteCourse)

	mux.HandleFunc("POST /api/v1/courses/{id}/prefetch", s.handleStartPrefetch)
	mux.HandleFunc("GET /api/v1/courses/{id}/prefetch", s.handleGetPrefetch)
	mux.HandleFunc("DELETE /api/v1/courses/{id}/prefetch", s.handleCancelPrefetch)

	mux.HandleFunc("PUT /api/v1/courses/{id}/overrides", s.handleUpsertOverride)
	mux.HandleFunc("DELETE /api/v1/courses/{id}/overrides/{hole}", s.handleDeleteOverride)

	mux.HandleFunc("POST /api/v1/session/course", s.handleSelectCourse)
	mux.HandleFunc("POST /api/v1/session/hole", s.handleSelectHole)
	mux.HandleFunc("POST /api/v1/session/layout", s.handleSelectLayout)

	mux.HandleFunc("GET /api/v1/cart", s.handleGetCart)
	mux.HandleFunc("POST /api/v1/cart/connect", s.handleConnectCart)
	mux.HandleFunc("POST /api/v1/cart/disconnect", s.handleDisconnectCart)

	if webFS != nil {
		mux.Handle("GET /", http.FileServer(http.FS(webFS)))
	}

	s.handler = mux
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// SetVersion attaches a build version string (e.g. git SHA) so kiosk clients auto-reload after OTA updates.
func (s *Server) SetVersion(v string) {
	s.version = v
}

// SetCartManager attaches the on-demand Navitas BLE telemetry manager.
func (s *Server) SetCartManager(m navitas.Manager) {
	s.cart = m
}

func (s *Server) broadcastSessionChange() {
	s.notifyMu.Lock()
	close(s.notifyCh)
	s.notifyCh = make(chan struct{})
	s.notifyMu.Unlock()
}

func (s *Server) sessionNotifyChan() <-chan struct{} {
	s.notifyMu.Lock()
	ch := s.notifyCh
	s.notifyMu.Unlock()
	return ch
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	count, err := s.tiles.Count(r.Context())
	if err != nil {
		s.logger.Error("count cached tiles", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	allSources := s.tiles.Sources()
	sourceInfos := make([]TileSourceInfo, 0, len(allSources))
	for _, src := range allSources {
		sourceInfos = append(sourceInfos, s.effectiveTileSourceInfo(r.Context(), src))
	}

	writeJSON(w, http.StatusOK, HealthResponse{
		Status:           "ok",
		Version:          s.version,
		GPSMode:          s.gps.Mode(),
		Offline:          s.tiles.Offline(),
		CanPowerOff:      s.canPowerOffFn(),
		CanHotspotUpdate: s.canHotspotUpdateFn(),
		HotspotUpdate:    s.hotspotUpdateStatusFn(),
		CachedTiles:      count,
		TileSource:       s.effectiveTileSourceInfo(r.Context(), s.defaultSource),
		TileSources:      sourceInfos,
		Thermal:          system.ReadThermal(""),
		Fix:              s.gps.Latest(),
	})
}

func (s *Server) handlePowerOff(w http.ResponseWriter, _ *http.Request) {
	if !s.canPowerOffFn() {
		http.Error(w, "system poweroff is disabled outside Raspberry Pi hardware", http.StatusForbidden)
		return
	}
	if err := s.powerOffCheckFn(); err != nil {
		s.logger.Warn("poweroff permission check failed", "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.logger.Info("host poweroff requested via UI")
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "shutting_down"})

	delay := s.powerOffDelay
	go func() {
		if delay > 0 {
			time.Sleep(delay)
		}
		if err := s.powerOffFn(); err != nil {
			s.logger.Error("host poweroff command failed", "err", err)
		}
	}()
}

func (s *Server) handleHotspotUpdate(w http.ResponseWriter, _ *http.Request) {
	if !s.canHotspotUpdateFn() {
		http.Error(w, "hotspot update is disabled outside Raspberry Pi hardware", http.StatusForbidden)
		return
	}
	if err := s.hotspotUpdateCheckFn(); err != nil {
		s.logger.Warn("hotspot update permission check failed", "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := s.hotspotUpdateStartFn(); err != nil {
		s.logger.Error("hotspot update start failed", "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.logger.Info("on-demand hotspot update requested via UI")
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "updating"})
}

func (s *Server) effectiveTileSourceInfo(ctx context.Context, src tiles.Source) TileSourceInfo {
	label := src.Label
	if label == "" {
		label = src.Name
	}
	maxZoom := src.MaxZoom
	// In offline mode, cap MapLibre's raster source maxzoom to the deepest zoom cached locally
	// so zooming further smoothly overzooms cached tiles instead of blanking out.
	if s.tiles.Offline() && !src.LocalOnly {
		if cachedMax, ok := s.tiles.MaxCachedZoom(ctx, src.Name); ok && cachedMax < maxZoom {
			maxZoom = cachedMax
		}
	}
	return TileSourceInfo{
		Name:        src.Name,
		Label:       label,
		MinZoom:     src.MinZoom,
		MaxZoom:     maxZoom,
		Attribution: src.Attribution,
		LocalOnly:   src.LocalOnly,
	}
}

func (s *Server) handleTile(w http.ResponseWriter, r *http.Request) {
	source := r.PathValue("source")
	z, errZ := strconv.Atoi(r.PathValue("z"))
	x, errX := strconv.Atoi(r.PathValue("x"))
	y, errY := strconv.Atoi(r.PathValue("y"))
	if errZ != nil || errX != nil || errY != nil {
		http.Error(w, "invalid tile coordinates", http.StatusBadRequest)
		return
	}

	tile, err := s.tiles.Get(r.Context(), source, z, x, y)
	if err != nil {
		switch {
		case errors.Is(err, tiles.ErrUnknownSource), errors.Is(err, tiles.ErrInvalidCoord):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, tiles.ErrTileNotFound):
			// Return 404 (not 204) so MapLibre GL JS falls back to overzooming loaded parent tiles
			// rather than rendering an empty black tile.
			w.Header().Set("X-Tile-Cache", tile.CacheStatus)
			w.WriteHeader(http.StatusNotFound)
		default:
			s.logger.Warn("tile fetch failed", "source", source, "z", z, "x", x, "y", y, "err", err)
			w.Header().Set("X-Tile-Cache", "ERROR")
			w.WriteHeader(http.StatusBadGateway)
		}
		return
	}

	w.Header().Set("Content-Type", tile.ContentType)
	w.Header().Set("X-Tile-Cache", tile.CacheStatus)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(tile.Data)
}

func (s *Server) buildTelemetryMessage(fix gps.Fix, cartSnap *navitas.Telemetry) StreamMessage {
	play := s.session.Evaluate(fixPoint(fix))
	if cartSnap == nil && s.cart != nil {
		snap := s.cart.Snapshot()
		cartSnap = &snap
	}
	return StreamMessage{
		Type:    "telemetry",
		Version: s.version,
		Mode:    s.gps.Mode(),
		Offline: s.tiles.Offline(),
		Fix:     fix,
		Play:    play,
		Cart:    cartSnap,
	}
}

func (s *Server) handleTelemetry(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.buildTelemetryMessage(s.gps.Latest(), nil))
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Allow local Vite dev server origins in dev mode.
	})
	if err != nil {
		s.logger.Warn("websocket accept failed", "err", err)
		return
	}
	defer conn.CloseNow()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Drain client frames so close/ping frames are handled cleanly.
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()

	var lastWrite time.Time
	writeFrame := func(fix gps.Fix, cartSnap *navitas.Telemetry) error {
		writeCtx, writeCancel := context.WithTimeout(ctx, 5*time.Second)
		defer writeCancel()
		if err := wsjson.Write(writeCtx, conn, s.buildTelemetryMessage(fix, cartSnap)); err != nil {
			return err
		}
		lastWrite = time.Now()
		return nil
	}

	fixes := s.gps.Subscribe(ctx)
	var cartCh <-chan navitas.Telemetry
	if s.cart != nil {
		cartCh = s.cart.Subscribe(ctx)
	}
	heartbeat := time.NewTicker(2 * time.Second)
	defer heartbeat.Stop()

	for {
		sessionCh := s.sessionNotifyChan()
		select {
		case <-ctx.Done():
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return
		case fix, ok := <-fixes:
			if !ok {
				return
			}
			if err := writeFrame(fix, nil); err != nil {
				return
			}
		case cartSnap, ok := <-cartCh:
			if !ok {
				cartCh = nil
				continue
			}
			snapCopy := cartSnap
			if err := writeFrame(s.gps.Latest(), &snapCopy); err != nil {
				return
			}
		case <-sessionCh:
			if err := writeFrame(s.gps.Latest(), nil); err != nil {
				return
			}
		case <-heartbeat.C:
			// Emit periodic keepalive telemetry even when gpsd is quiet so iPadOS
			// Safari/PWA clients can reliably distinguish live vs stalled sockets.
			if lastWrite.IsZero() || time.Since(lastWrite) >= 2*time.Second {
				if err := writeFrame(s.gps.Latest(), nil); err != nil {
					return
				}
			}
		}
	}
}

func (s *Server) handleGetCart(w http.ResponseWriter, _ *http.Request) {
	if s.cart == nil {
		writeJSON(w, http.StatusOK, navitas.Telemetry{State: navitas.StateDisconnected, Gear: "N", StatusMessage: "Unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, s.cart.Snapshot())
}

func (s *Server) handleConnectCart(w http.ResponseWriter, _ *http.Request) {
	if s.cart == nil {
		http.Error(w, "cart telemetry unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := s.cart.Connect(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, navitas.Telemetry{
			State:         navitas.StateError,
			Gear:          "N",
			Error:         err.Error(),
			StatusMessage: err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, s.cart.Snapshot())
}

func (s *Server) handleDisconnectCart(w http.ResponseWriter, _ *http.Request) {
	if s.cart == nil {
		writeJSON(w, http.StatusOK, navitas.Telemetry{State: navitas.StateDisconnected, Gear: "N", StatusMessage: "Disconnected"})
		return
	}
	_ = s.cart.Disconnect()
	writeJSON(w, http.StatusOK, s.cart.Snapshot())
}

func (s *Server) handleSimFix(w http.ResponseWriter, r *http.Request) {
	if s.sim == nil {
		http.Error(w, "gps simulator is disabled", http.StatusForbidden)
		return
	}

	var req SimFixRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}
	if req.Lat < -90 || req.Lat > 90 || req.Lon < -180 || req.Lon > 180 {
		http.Error(w, "lat/lon out of range", http.StatusBadRequest)
		return
	}

	fix := s.sim.SetFix(req.Lat, req.Lon, req.HeadingDeg, req.SpeedMps)
	writeJSON(w, http.StatusOK, fix)
}

func (s *Server) handleListCourses(w http.ResponseWriter, r *http.Request) {
	if s.courses == nil {
		writeJSON(w, http.StatusOK, []golf.CourseSummary{})
		return
	}
	list, err := s.courses.ListCourses(r.Context())
	if err != nil {
		s.logger.Error("list courses", "err", err)
		http.Error(w, "failed to list courses", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleNearbyCourses(w http.ResponseWriter, r *http.Request) {
	if s.osm == nil {
		http.Error(w, "osm client unavailable", http.StatusServiceUnavailable)
		return
	}
	if s.tiles.Offline() {
		http.Error(w, "cannot search OpenStreetMap in offline mode", http.StatusServiceUnavailable)
		return
	}

	fix := s.gps.Latest()
	lat, lon := fix.Lat, fix.Lon
	if v := r.URL.Query().Get("lat"); v != "" {
		parsed, err := strconv.ParseFloat(v, 64)
		if err != nil || parsed < -90 || parsed > 90 {
			http.Error(w, "invalid lat", http.StatusBadRequest)
			return
		}
		lat = parsed
	}
	if v := r.URL.Query().Get("lon"); v != "" {
		parsed, err := strconv.ParseFloat(v, 64)
		if err != nil || parsed < -180 || parsed > 180 {
			http.Error(w, "invalid lon", http.StatusBadRequest)
			return
		}
		lon = parsed
	}

	radiusM := 20000
	if v := r.URL.Query().Get("radius"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			radiusM = parsed
		}
	}
	query := r.URL.Query().Get("q")

	candidates, err := s.osm.SearchNearby(r.Context(), lat, lon, radiusM, query)
	if err != nil {
		s.logger.Warn("osm nearby search failed", "lat", lat, "lon", lon, "err", err)
		http.Error(w, "nearby course search failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, candidates)
}

func (s *Server) handleImportCourse(w http.ResponseWriter, r *http.Request) {
	if s.osm == nil || s.courses == nil {
		http.Error(w, "course import unavailable", http.StatusServiceUnavailable)
		return
	}
	if s.tiles.Offline() {
		http.Error(w, "cannot import from OpenStreetMap in offline mode", http.StatusServiceUnavailable)
		return
	}

	var req ImportCourseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	course, err := s.osm.ImportCourse(r.Context(), req.OSMType, req.OSMID, req.Name, req.BBox)
	if err != nil {
		s.logger.Warn("osm import failed", "type", req.OSMType, "id", req.OSMID, "err", err)
		http.Error(w, "course import failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	if err := s.courses.SaveCourse(r.Context(), course); err != nil {
		s.logger.Error("save imported course", "id", course.ID, "err", err)
		http.Error(w, "failed to save course", http.StatusInternalServerError)
		return
	}

	// Re-apply any saved manual pin overrides if re-importing an existing course.
	if merged, err := s.courses.GetCourseWithOverrides(r.Context(), course.ID); err == nil {
		course = merged
	}

	fix := s.gps.Latest()
	if activeHole := s.session.SetCourse(course, fixPoint(fix)); activeHole != nil {
		if req.JumpToTee && s.sim != nil {
			bearing := golf.BearingDeg(activeHole.Tee, activeHole.Green.Center)
			s.sim.SetFix(activeHole.Tee.Lat, activeHole.Tee.Lon, &bearing, 0)
		}
	}
	s.broadcastSessionChange()

	writeJSON(w, http.StatusOK, s.session.ActiveCourse())
}

func (s *Server) handleActiveCourse(w http.ResponseWriter, r *http.Request) {
	course := s.session.ActiveCourse()
	if course == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, course)
}

func (s *Server) handleDeleteCourse(w http.ResponseWriter, r *http.Request) {
	if s.courses == nil {
		http.Error(w, "course store unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	if err := s.courses.DeleteCourse(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "course not found", http.StatusNotFound)
			return
		}
		http.Error(w, "failed to delete course", http.StatusInternalServerError)
		return
	}
	if active := s.session.ActiveCourse(); active != nil && active.ID == id {
		s.session.ClearCourse()
		s.broadcastSessionChange()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSelectCourse(w http.ResponseWriter, r *http.Request) {
	if s.courses == nil {
		http.Error(w, "course store unavailable", http.StatusServiceUnavailable)
		return
	}
	var req SelectCourseRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	course, err := s.courses.GetCourseWithOverrides(r.Context(), req.CourseID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "course not found", http.StatusNotFound)
			return
		}
		http.Error(w, "failed to load course", http.StatusInternalServerError)
		return
	}

	fix := s.gps.Latest()
	if activeHole := s.session.SetCourse(course, fixPoint(fix)); activeHole != nil {
		if req.JumpToTee && s.sim != nil {
			bearing := golf.BearingDeg(activeHole.Tee, activeHole.Green.Center)
			s.sim.SetFix(activeHole.Tee.Lat, activeHole.Tee.Lon, &bearing, 0)
		}
	}
	s.broadcastSessionChange()

	writeJSON(w, http.StatusOK, s.session.ActiveCourse())
}

func (s *Server) handleSelectHole(w http.ResponseWriter, r *http.Request) {
	var req SelectHoleRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	hole, ok := s.session.SelectHole(req.Hole)
	if !ok {
		http.Error(w, "hole not found in active course", http.StatusNotFound)
		return
	}

	if req.JumpToTee && s.sim != nil {
		bearing := golf.BearingDeg(hole.Tee, hole.Green.Center)
		s.sim.SetFix(hole.Tee.Lat, hole.Tee.Lon, &bearing, 0)
	}
	s.broadcastSessionChange()

	fix := s.gps.Latest()
	writeJSON(w, http.StatusOK, s.session.Evaluate(fixPoint(fix)))
}

func (s *Server) handleSelectLayout(w http.ResponseWriter, r *http.Request) {
	var req SelectLayoutRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	hole, ok := s.session.SelectLayout(req.LayoutID)
	if !ok {
		http.Error(w, "layout not found in active course", http.StatusNotFound)
		return
	}

	if req.JumpToTee && s.sim != nil {
		bearing := golf.BearingDeg(hole.Tee, hole.Green.Center)
		s.sim.SetFix(hole.Tee.Lat, hole.Tee.Lon, &bearing, 0)
	}
	s.broadcastSessionChange()

	fix := s.gps.Latest()
	writeJSON(w, http.StatusOK, s.session.Evaluate(fixPoint(fix)))
}

func fixPoint(fix gps.Fix) golf.Point {
	if fix.FixMode < 2 {
		return golf.Point{}
	}
	return golf.Point{Lat: fix.Lat, Lon: fix.Lon}
}

func (s *Server) handleStartPrefetch(w http.ResponseWriter, r *http.Request) {
	if s.courses == nil {
		http.Error(w, "course store unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	course, err := s.courses.GetCourse(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "course not found", http.StatusNotFound)
			return
		}
		http.Error(w, "failed to load course", http.StatusInternalServerError)
		return
	}

	var req PrefetchRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	}
	sourceName := req.Source
	if sourceName == "" {
		sourceName = s.defaultSource.Name
	}
	minZ := req.MinZoom
	if minZ <= 0 {
		minZ = 14
	}
	maxZ := req.MaxZoom
	if maxZ <= 0 {
		if src, ok := s.tiles.Source(sourceName); ok {
			maxZ = src.MaxZoom
		} else {
			maxZ = 19
		}
	}

	bbox := tiles.BBox{
		MinLat: course.BBox.MinLat,
		MinLon: course.BBox.MinLon,
		MaxLat: course.BBox.MaxLat,
		MaxLon: course.BBox.MaxLon,
	}
	if bbox.MaxLat <= bbox.MinLat || bbox.MaxLon <= bbox.MinLon {
		http.Error(w, "course is missing bounding box", http.StatusBadRequest)
		return
	}

	status, err := s.prefetch.Start(course.ID, sourceName, bbox, minZ, maxZ)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusAccepted, status)
}

func (s *Server) handleGetPrefetch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	writeJSON(w, http.StatusOK, s.prefetch.Status(id))
}

func (s *Server) handleCancelPrefetch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.prefetch.Cancel(id)
	writeJSON(w, http.StatusOK, s.prefetch.Status(id))
}

func (s *Server) handleUpsertOverride(w http.ResponseWriter, r *http.Request) {
	if s.courses == nil {
		http.Error(w, "course store unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	if _, err := s.courses.GetCourse(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "course not found", http.StatusNotFound)
			return
		}
		http.Error(w, "failed to load course", http.StatusInternalServerError)
		return
	}

	var ov golf.HoleOverride
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&ov); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}
	if ov.HoleNumber <= 0 || (ov.Tee == nil && ov.GreenCenter == nil) {
		http.Error(w, "holeNumber and at least one of tee or greenCenter are required", http.StatusBadRequest)
		return
	}
	if ov.Tee != nil && (ov.Tee.Lat < -90 || ov.Tee.Lat > 90 || ov.Tee.Lon < -180 || ov.Tee.Lon > 180) {
		http.Error(w, "tee lat/lon out of range", http.StatusBadRequest)
		return
	}
	if ov.GreenCenter != nil && (ov.GreenCenter.Lat < -90 || ov.GreenCenter.Lat > 90 || ov.GreenCenter.Lon < -180 || ov.GreenCenter.Lon > 180) {
		http.Error(w, "greenCenter lat/lon out of range", http.StatusBadRequest)
		return
	}

	if err := s.courses.UpsertOverride(r.Context(), id, ov); err != nil {
		http.Error(w, "failed to save override", http.StatusInternalServerError)
		return
	}

	merged, err := s.courses.GetCourseWithOverrides(r.Context(), id)
	if err != nil {
		http.Error(w, "failed to reload course", http.StatusInternalServerError)
		return
	}
	s.session.UpdateCourse(merged)
	s.broadcastSessionChange()
	if active := s.session.ActiveCourse(); active != nil && active.ID == merged.ID {
		writeJSON(w, http.StatusOK, active)
		return
	}
	writeJSON(w, http.StatusOK, golf.EnsureLayouts(merged))
}

func (s *Server) handleDeleteOverride(w http.ResponseWriter, r *http.Request) {
	if s.courses == nil {
		http.Error(w, "course store unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	holeNum, err := strconv.Atoi(r.PathValue("hole"))
	if err != nil || holeNum <= 0 {
		http.Error(w, "invalid hole number", http.StatusBadRequest)
		return
	}

	if err := s.courses.DeleteOverride(r.Context(), id, holeNum); err != nil {
		http.Error(w, "failed to delete override", http.StatusInternalServerError)
		return
	}

	merged, err := s.courses.GetCourseWithOverrides(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "course not found", http.StatusNotFound)
			return
		}
		http.Error(w, "failed to reload course", http.StatusInternalServerError)
		return
	}
	s.session.UpdateCourse(merged)
	s.broadcastSessionChange()
	if active := s.session.ActiveCourse(); active != nil && active.ID == merged.ID {
		writeJSON(w, http.StatusOK, active)
		return
	}
	writeJSON(w, http.StatusOK, golf.EnsureLayouts(merged))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
