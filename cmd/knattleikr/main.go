package main

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/NDex30/knattleikr/internal/api"
	"github.com/NDex30/knattleikr/internal/golf"
	"github.com/NDex30/knattleikr/internal/gps"
	"github.com/NDex30/knattleikr/internal/navitas"
	"github.com/NDex30/knattleikr/internal/osm"
	"github.com/NDex30/knattleikr/internal/store"
	"github.com/NDex30/knattleikr/internal/tiles"
	"github.com/NDex30/knattleikr/web"
)

var buildVersion = "dev"

func main() {
	var (
		addr       = flag.String("addr", ":8080", "HTTP listen address")
		dataDir    = flag.String("data-dir", "./data", "directory for SQLite caches and course data")
		gpsMode    = flag.String("gps", "sim", "GPS provider mode: sim or gpsd")
		gpsdAddr   = flag.String("gpsd-addr", gps.DefaultGPSDAddr, "gpsd TCP address when -gps=gpsd")
		simLat     = flag.Float64("sim-lat", gps.DefaultSimLat, "initial simulated GPS latitude")
		simLon     = flag.Float64("sim-lon", gps.DefaultSimLon, "initial simulated GPS longitude")
		tileSource = flag.String("tile-source", "esri", "default satellite tile source: esri (z19), usgs (z16), or local-<name>")
		mbtiles    = flag.String("mbtiles", "", "optional path to a local .mbtiles archive (sets it as default tile source)")
		offline     = flag.Bool("offline", false, "disable upstream tile and OSM fetches (cache-only mode)")
		navitasAddr = flag.String("navitas-addr", "", "optional Navitas BLE MAC address (empty auto-discovers TAC_*)")
		webDir      = flag.String("web-dir", "", "optional directory to serve frontend from disk instead of embedded bundle")
	)
	flag.Parse()

	customSimCoords := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "sim-lat" || f.Name == "sim-lon" {
			customSimCoords = true
		}
	})

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var provider gps.Provider
	switch *gpsMode {
	case "sim":
		provider = gps.NewSimProvider(*simLat, *simLon)
	case "gpsd":
		provider = gps.NewGPSDProvider(ctx, *gpsdAddr, logger)
	default:
		logger.Error("unsupported gps mode (want sim or gpsd)", "mode", *gpsMode)
		os.Exit(1)
	}

	tileDBPath := filepath.Join(*dataDir, "tiles.db")
	tileProxy, err := tiles.NewProxy(tileDBPath, tiles.DefaultSources(), *offline)
	if err != nil {
		logger.Error("failed to open tile proxy", "path", tileDBPath, "err", err)
		os.Exit(1)
	}
	defer tileProxy.Close()

	// Auto-discover any local *.mbtiles archives in <dataDir>/mbtiles/ (e.g. TxGIO 6-inch aerials).
	mbtilesDir := filepath.Join(*dataDir, "mbtiles")
	if loaded, err := tileProxy.LoadMBTilesDir(mbtilesDir); err != nil {
		logger.Warn("failed loading some mbtiles archives", "dir", mbtilesDir, "err", err)
	} else {
		for _, src := range loaded {
			logger.Info("registered local mbtiles source", "source", src.Name, "label", src.Label, "maxZoom", src.MaxZoom)
		}
	}

	selectedTileSource := *tileSource
	if *mbtiles != "" {
		info, err := tileProxy.RegisterMBTiles("local-custom", *mbtiles)
		if err != nil {
			logger.Error("failed to open -mbtiles archive", "path", *mbtiles, "err", err)
			os.Exit(1)
		}
		logger.Info("registered explicit mbtiles source", "source", info.Name, "label", info.Label, "maxZoom", info.MaxZoom)
		selectedTileSource = info.Name
	}

	if _, ok := tileProxy.Source(selectedTileSource); !ok {
		logger.Error("unknown tile source", "source", selectedTileSource)
		os.Exit(1)
	}

	courseDBPath := filepath.Join(*dataDir, "knattleikr.db")
	courseStore, err := store.Open(courseDBPath)
	if err != nil {
		logger.Error("failed to open course store", "path", courseDBPath, "err", err)
		os.Exit(1)
	}
	defer courseStore.Close()

	session := golf.NewSession()
	// Auto-load the most recently used cached course on boot for immediate play.
	if cached, err := courseStore.ListCourses(context.Background()); err == nil && len(cached) > 0 {
		if latestCourse, err := courseStore.GetCourseWithOverrides(context.Background(), cached[0].ID); err == nil {
			if sim, ok := provider.(*gps.SimProvider); ok && !customSimCoords {
				if hole1 := session.SetCourse(latestCourse, golf.Point{}); hole1 != nil {
					bearing := golf.BearingDeg(hole1.Tee, hole1.Green.Center)
					sim.SetFix(hole1.Tee.Lat, hole1.Tee.Lon, &bearing, 0)
				}
			} else {
				fix := provider.Latest()
				session.SetCourse(latestCourse, golf.Point{Lat: fix.Lat, Lon: fix.Lon})
			}
			logger.Info("auto-loaded cached course", "course", latestCourse.Name, "holes", len(latestCourse.Holes))
		}
	}

	var staticFS fs.FS
	if *webDir != "" {
		staticFS = os.DirFS(*webDir)
		logger.Info("serving frontend from disk", "dir", *webDir)
	} else {
		staticFS, err = web.DistFS()
		if err != nil {
			logger.Error("failed to load embedded frontend", "err", err)
			os.Exit(1)
		}
	}

	var cartMgr navitas.Manager
	if *gpsMode == "sim" {
		cartMgr = navitas.NewSimManager()
	} else {
		cartMgr = navitas.NewBLEManager(*navitasAddr, "TAC_", logger)
	}
	defer cartMgr.Close()

	osmClient := osm.NewClient("", "", "")
	apiServer := api.NewServer(provider, tileProxy, courseStore, osmClient, session, selectedTileSource, staticFS, logger)
	apiServer.SetVersion(buildVersion)
	apiServer.SetCartManager(cartMgr)
	srv := &http.Server{
		Addr:              *addr,
		Handler:           apiServer,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("knattleikr server listening",
			"version", buildVersion,
			"addr", *addr,
			"gps", provider.Mode(),
			"tileSource", selectedTileSource,
			"offline", *offline,
			"tileDB", tileDBPath,
			"courseDB", courseDBPath,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server exited unexpectedly", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down knattleikr server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
