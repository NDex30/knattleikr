package tiles

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func createTestMBTiles(t *testing.T, path string, z, x, xyzY int, tileData []byte) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open test mbtiles: %v", err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE metadata (name TEXT, value TEXT);
		CREATE TABLE tiles (zoom_level INTEGER, tile_column INTEGER, tile_row INTEGER, tile_data BLOB);
		INSERT INTO metadata (name, value) VALUES
			('name', 'TxGIO Onion Creek 6in'),
			('attribution', 'TxGIO / TNRIS Public Domain'),
			('minzoom', '15'),
			('maxzoom', '20');
	`)
	if err != nil {
		t.Fatalf("init test mbtiles schema: %v", err)
	}

	// Standard MBTiles stores tile_row using TMS Y (flipped from XYZ).
	tmsY := (1 << z) - 1 - xyzY
	if _, err := db.Exec(`INSERT INTO tiles (zoom_level, tile_column, tile_row, tile_data) VALUES (?, ?, ?, ?)`, z, x, tmsY, tileData); err != nil {
		t.Fatalf("insert test mbtiles tile: %v", err)
	}
}

func TestMBTilesLoadingAndTMSFlip(t *testing.T) {
	dir := t.TempDir()
	mbDir := filepath.Join(dir, "mbtiles")
	if err := os.MkdirAll(mbDir, 0o755); err != nil {
		t.Fatalf("mkdir mbtiles: %v", err)
	}

	fakePNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0xAA, 0xBB}
	createTestMBTiles(t, filepath.Join(mbDir, "Onion Creek.mbtiles"), 17, 29934, 53954, fakePNG)

	// Open proxy in offline=true mode to prove local MBTiles serves with zero network.
	proxy, err := NewProxy(filepath.Join(dir, "tiles.db"), DefaultSources(), true)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	defer proxy.Close()

	loaded, err := proxy.LoadMBTilesDir(mbDir)
	if err != nil {
		t.Fatalf("LoadMBTilesDir: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("expected 1 loaded mbtiles source, got %d", len(loaded))
	}
	src := loaded[0]
	if src.Name != "local-onion-creek" || src.Label != "TxGIO Onion Creek 6in" || src.MaxZoom != 20 || !src.LocalOnly {
		t.Fatalf("unexpected mbtiles metadata: %+v", src)
	}

	tile, err := proxy.Get(context.Background(), src.Name, 17, 29934, 53954)
	if err != nil {
		t.Fatalf("proxy.Get mbtiles failed: %v", err)
	}
	if tile.CacheStatus != "MBTILES" || tile.ContentType != "image/png" || !bytes.Equal(tile.Data, fakePNG) {
		t.Fatalf("unexpected mbtiles tile: status=%s ct=%s len=%d", tile.CacheStatus, tile.ContentType, len(tile.Data))
	}
}

func TestPrefetcherCachesCourseAndSkipsOnRerun(t *testing.T) {
	fakeJPG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(fakeJPG)
	}))
	defer upstream.Close()

	proxy, err := NewProxy(
		filepath.Join(t.TempDir(), "tiles.db"),
		map[string]Source{
			"test": {Name: "test", URLTemplate: upstream.URL + "/{z}/{y}/{x}", MaxZoom: 16},
		},
		false,
	)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	defer proxy.Close()

	pf := NewPrefetcher(proxy, 2)
	bbox := BBox{MinLat: 30.129, MinLon: -97.794, MaxLat: 30.144, MaxLon: -97.775}

	status, err := pf.Start("course-1", "test", bbox, 14, 15)
	if err != nil {
		t.Fatalf("Start prefetch 1: %v", err)
	}
	if status.Total == 0 {
		t.Fatal("expected non-zero tiles to prefetch")
	}

	waitDone := func() PrefetchStatus {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			st := pf.Status("course-1")
			if st.State == "done" || st.State == "error" || st.State == "canceled" {
				return st
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("timed out waiting for prefetch")
		return PrefetchStatus{}
	}

	done1 := waitDone()
	if done1.State != "done" || done1.Completed != done1.Total || done1.Failed != 0 {
		t.Fatalf("unexpected prefetch 1 result: %+v", done1)
	}
	hitsAfterFirst := upstreamHits.Load()
	if hitsAfterFirst != int32(done1.Total) {
		t.Fatalf("expected %d upstream hits, got %d", done1.Total, hitsAfterFirst)
	}

	// Second prefetch over the same course should skip 100% of tiles with zero upstream hits.
	if _, err := pf.Start("course-1", "test", bbox, 14, 15); err != nil {
		t.Fatalf("Start prefetch 2: %v", err)
	}
	done2 := waitDone()
	if done2.State != "done" || done2.Skipped != done2.Total {
		t.Fatalf("expected all tiles skipped on rerun, got %+v", done2)
	}
	if upstreamHits.Load() != hitsAfterFirst {
		t.Fatalf("expected zero additional upstream hits on rerun")
	}
}
