package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/NDex30/knattleikr/internal/gps"
	"github.com/NDex30/knattleikr/internal/tiles"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Server wires HTTP REST, tile proxy, WebSocket stream, and static frontend routes.
type Server struct {
	gps           gps.Provider
	sim           *gps.SimProvider // non-nil only when running in sim mode
	tiles         *tiles.Proxy
	defaultSource tiles.Source
	webFS         fs.FS
	logger        *slog.Logger
	handler       http.Handler
}

type TileSourceInfo struct {
	Name        string `json:"name"`
	MaxZoom     int    `json:"maxZoom"`
	Attribution string `json:"attribution"`
}

type StreamMessage struct {
	Type    string  `json:"type"`
	Mode    string  `json:"mode"`
	Offline bool    `json:"offline"`
	Fix     gps.Fix `json:"fix"`
}

type HealthResponse struct {
	Status      string         `json:"status"`
	GPSMode     string         `json:"gpsMode"`
	Offline     bool           `json:"offline"`
	CachedTiles int64          `json:"cachedTiles"`
	TileSource  TileSourceInfo `json:"tileSource"`
	Fix         gps.Fix        `json:"fix"`
}

type SimFixRequest struct {
	Lat        float64  `json:"lat"`
	Lon        float64  `json:"lon"`
	HeadingDeg *float64 `json:"headingDeg,omitempty"`
	SpeedMps   float64  `json:"speedMps,omitempty"`
}

func NewServer(provider gps.Provider, tileProxy *tiles.Proxy, defaultTileSource string, webFS fs.FS, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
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
		defaultSource: src,
		webFS:         webFS,
		logger:        logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/tiles/{source}/{z}/{x}/{y}", s.handleTile)
	mux.HandleFunc("GET /api/v1/stream", s.handleStream)
	mux.HandleFunc("POST /api/v1/dev/sim-fix", s.handleSimFix)
	if webFS != nil {
		mux.Handle("GET /", http.FileServer(http.FS(webFS)))
	}

	s.handler = mux
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	count, err := s.tiles.Count(r.Context())
	if err != nil {
		s.logger.Error("count cached tiles", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, HealthResponse{
		Status:      "ok",
		GPSMode:     s.gps.Mode(),
		Offline:     s.tiles.Offline(),
		CachedTiles: count,
		TileSource: TileSourceInfo{
			Name:        s.defaultSource.Name,
			MaxZoom:     s.defaultSource.MaxZoom,
			Attribution: s.defaultSource.Attribution,
		},
		Fix: s.gps.Latest(),
	})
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
			w.Header().Set("X-Tile-Cache", tile.CacheStatus)
			w.WriteHeader(http.StatusNoContent)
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

	fixes := s.gps.Subscribe(ctx)
	for {
		select {
		case <-ctx.Done():
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return
		case fix, ok := <-fixes:
			if !ok {
				return
			}
			writeCtx, writeCancel := context.WithTimeout(ctx, 5*time.Second)
			err := wsjson.Write(writeCtx, conn, StreamMessage{
				Type:    "telemetry",
				Mode:    s.gps.Mode(),
				Offline: s.tiles.Offline(),
				Fix:     fix,
			})
			writeCancel()
			if err != nil {
				return
			}
		}
	}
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
