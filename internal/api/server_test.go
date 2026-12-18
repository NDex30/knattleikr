package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NDex30/knattleikr/internal/gps"
	"github.com/NDex30/knattleikr/internal/tiles"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestHealthSimFixAndWebSocketStream(t *testing.T) {
	fakeTile := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(fakeTile)
	}))
	defer upstream.Close()

	tileProxy, err := tiles.NewProxy(
		filepath.Join(t.TempDir(), "tiles.db"),
		map[string]tiles.Source{
			"usgs": {Name: "usgs", URLTemplate: upstream.URL + "/{z}/{y}/{x}", MaxZoom: 19},
		},
		false,
	)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	defer tileProxy.Close()

	sim := gps.NewSimProvider(30.2896, -97.7756)
	srv := httptest.NewServer(NewServer(sim, tileProxy, "usgs", nil, nil))
	defer srv.Close()

	// 1. Tile endpoint caches MISS then HIT.
	resp, err := http.Get(srv.URL + "/api/v1/tiles/usgs/17/29934/54321")
	if err != nil {
		t.Fatalf("tile GET 1: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Tile-Cache") != "MISS" {
		t.Fatalf("expected 200 MISS, got %d %s", resp.StatusCode, resp.Header.Get("X-Tile-Cache"))
	}

	resp2, err := http.Get(srv.URL + "/api/v1/tiles/usgs/17/29934/54321")
	if err != nil {
		t.Fatalf("tile GET 2: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || resp2.Header.Get("X-Tile-Cache") != "HIT" {
		t.Fatalf("expected 200 HIT, got %d %s", resp2.StatusCode, resp2.Header.Get("X-Tile-Cache"))
	}

	// 2. Health endpoint reflects cached tile count and sim mode.
	hResp, err := http.Get(srv.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("health GET: %v", err)
	}
	defer hResp.Body.Close()
	var health HealthResponse
	if err := json.NewDecoder(hResp.Body).Decode(&health); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if health.Status != "ok" || health.GPSMode != "sim" || health.CachedTiles != 1 {
		t.Fatalf("unexpected health response: %+v", health)
	}

	// 3. WebSocket stream receives initial fix and immediately reflects POST /api/v1/dev/sim-fix.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/stream"
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}
	defer conn.CloseNow()

	var msg1 StreamMessage
	if err := wsjson.Read(ctx, conn, &msg1); err != nil {
		t.Fatalf("read initial ws msg: %v", err)
	}
	if msg1.Fix.Lat != 30.2896 {
		t.Fatalf("unexpected initial ws lat: %+v", msg1.Fix)
	}

	payload := bytes.NewBufferString(`{"lat":30.2910,"lon":-97.7740}`)
	simResp, err := http.Post(srv.URL+"/api/v1/dev/sim-fix", "application/json", payload)
	if err != nil {
		t.Fatalf("sim-fix POST: %v", err)
	}
	simResp.Body.Close()
	if simResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from sim-fix, got %d", simResp.StatusCode)
	}

	var msg2 StreamMessage
	if err := wsjson.Read(ctx, conn, &msg2); err != nil {
		t.Fatalf("read updated ws msg: %v", err)
	}
	if msg2.Fix.Lat != 30.2910 || msg2.Fix.Lon != -97.7740 {
		t.Fatalf("expected updated sim fix over ws, got %+v", msg2.Fix)
	}

	// 4. Out-of-range coordinates rejected with 400.
	badResp, err := http.Post(srv.URL+"/api/v1/dev/sim-fix", "application/json", bytes.NewBufferString(`{"lat":999,"lon":0}`))
	if err != nil {
		t.Fatalf("bad sim-fix POST: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid lat, got %d", badResp.StatusCode)
	}
}
