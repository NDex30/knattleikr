package tiles

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestProxyCachesTilesAndServesOffline(t *testing.T) {
	fakePNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01, 0x02}
	var upstreamHits atomic.Int32

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		switch r.URL.Path {
		case "/tile/15/13000/7500":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(fakePNG)
		case "/tile/15/13000/9999":
			// Simulates ArcGIS returning an HTML/XML error page with HTTP 200.
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>error</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	sources := map[string]Source{
		"test": {
			Name:        "test",
			URLTemplate: upstream.URL + "/tile/{z}/{y}/{x}",
			MaxZoom:     19,
		},
	}

	dbPath := filepath.Join(t.TempDir(), "tiles.db")
	proxy, err := NewProxy(dbPath, sources, false)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}

	ctx := context.Background()

	// 1. First fetch hits upstream and populates SQLite cache.
	tile, err := proxy.Get(ctx, "test", 15, 7500, 13000)
	if err != nil {
		t.Fatalf("first Get failed: %v", err)
	}
	if tile.CacheStatus != "MISS" {
		t.Fatalf("expected MISS, got %s", tile.CacheStatus)
	}
	if !bytes.Equal(tile.Data, fakePNG) {
		t.Fatalf("tile bytes mismatch")
	}

	// 2. Non-image 200 responses must be rejected and NOT cached.
	if _, err := proxy.Get(ctx, "test", 15, 9999, 13000); !errors.Is(err, ErrTileNotFound) {
		t.Fatalf("expected ErrTileNotFound for text/html response, got %v", err)
	}
	count, err := proxy.Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("expected exactly 1 cached tile, got %d (err=%v)", count, err)
	}

	// 3. Second fetch must come from cache with zero additional upstream requests.
	hitsBefore := upstreamHits.Load()
	cached, err := proxy.Get(ctx, "test", 15, 7500, 13000)
	if err != nil {
		t.Fatalf("second Get failed: %v", err)
	}
	if cached.CacheStatus != "HIT" {
		t.Fatalf("expected HIT, got %s", cached.CacheStatus)
	}
	if upstreamHits.Load() != hitsBefore {
		t.Fatalf("expected no upstream hit on cached tile")
	}
	_ = proxy.Close()

	// 4. Reopen in offline mode after stopping upstream: cached tile still serves; missing tile returns ErrTileNotFound.
	upstream.Close()
	offlineProxy, err := NewProxy(dbPath, sources, true)
	if err != nil {
		t.Fatalf("NewProxy offline: %v", err)
	}
	defer offlineProxy.Close()

	cachedOffline, err := offlineProxy.Get(ctx, "test", 15, 7500, 13000)
	if err != nil || cachedOffline.CacheStatus != "HIT" {
		t.Fatalf("expected offline cache HIT, got status=%s err=%v", cachedOffline.CacheStatus, err)
	}

	missing, err := offlineProxy.Get(ctx, "test", 15, 7501, 13000)
	if !errors.Is(err, ErrTileNotFound) || missing.CacheStatus != "OFFLINE" {
		t.Fatalf("expected OFFLINE ErrTileNotFound, got status=%s err=%v", missing.CacheStatus, err)
	}
}

func TestProxyValidation(t *testing.T) {
	proxy, err := NewProxy(filepath.Join(t.TempDir(), "tiles.db"), DefaultSources(), true)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	defer proxy.Close()

	ctx := context.Background()
	if _, err := proxy.Get(ctx, "nope", 10, 1, 1); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("expected ErrUnknownSource, got %v", err)
	}
	if _, err := proxy.Get(ctx, "usgs", 2, 4, 0); !errors.Is(err, ErrInvalidCoord) {
		t.Fatalf("expected ErrInvalidCoord for x >= 2^z, got %v", err)
	}
	if _, err := proxy.Get(ctx, "usgs", -1, 0, 0); !errors.Is(err, ErrInvalidCoord) {
		t.Fatalf("expected ErrInvalidCoord for negative zoom, got %v", err)
	}
	if _, err := proxy.Get(ctx, "usgs", 17, 29937, 53954); !errors.Is(err, ErrTileNotFound) {
		t.Fatalf("expected ErrTileNotFound above usgs MaxZoom (16), got %v", err)
	}
}
