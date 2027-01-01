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

	"github.com/NDex30/knattleikr/internal/golf"
	"github.com/NDex30/knattleikr/internal/gps"
	"github.com/NDex30/knattleikr/internal/osm"
	"github.com/NDex30/knattleikr/internal/store"
	"github.com/NDex30/knattleikr/internal/tiles"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestHealthSimFixCourseSelectionAndWebSocketStream(t *testing.T) {
	fakeTile := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(fakeTile)
	}))
	defer upstream.Close()

	dir := t.TempDir()
	tileProxy, err := tiles.NewProxy(
		filepath.Join(dir, "tiles.db"),
		map[string]tiles.Source{
			"esri": {Name: "esri", URLTemplate: upstream.URL + "/{z}/{y}/{x}", MaxZoom: 19},
		},
		false,
	)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	defer tileProxy.Close()

	courseStore, err := store.Open(filepath.Join(dir, "knattleikr.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer courseStore.Close()

	sampleCourse := golf.Course{
		ID:     "osm:way:1",
		Name:   "Sample Links",
		Center: golf.Point{Lat: 30.290, Lon: -97.775},
		BBox:   golf.BBox{MinLat: 30.289, MinLon: -97.776, MaxLat: 30.293, MaxLon: -97.774},
		Holes: []golf.Hole{
			{
				Number: 1,
				Par:    4,
				Tee:    golf.Point{Lat: 30.2896, Lon: -97.7756},
				Green:  golf.Green{Center: golf.Point{Lat: 30.2926, Lon: -97.7756}},
			},
			{
				Number: 2,
				Par:    3,
				Tee:    golf.Point{Lat: 30.2928, Lon: -97.7750},
				Green:  golf.Green{Center: golf.Point{Lat: 30.2913, Lon: -97.7750}},
			},
		},
	}
	if err := courseStore.SaveCourse(context.Background(), sampleCourse); err != nil {
		t.Fatalf("SaveCourse: %v", err)
	}

	sim := gps.NewSimProvider(30.2896, -97.7756)
	sess := golf.NewSession()
	srv := httptest.NewServer(NewServer(sim, tileProxy, courseStore, osm.NewClient("", "", ""), sess, "esri", nil, nil))
	defer srv.Close()

	// 1. Tile endpoint caches MISS then HIT.
	resp, err := http.Get(srv.URL + "/api/v1/tiles/esri/17/29934/54321")
	if err != nil {
		t.Fatalf("tile GET 1: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Tile-Cache") != "MISS" {
		t.Fatalf("expected 200 MISS, got %d %s", resp.StatusCode, resp.Header.Get("X-Tile-Cache"))
	}

	resp2, err := http.Get(srv.URL + "/api/v1/tiles/esri/17/29934/54321")
	if err != nil {
		t.Fatalf("tile GET 2: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || resp2.Header.Get("X-Tile-Cache") != "HIT" {
		t.Fatalf("expected 200 HIT, got %d %s", resp2.StatusCode, resp2.Header.Get("X-Tile-Cache"))
	}

	// 2. Select saved course and verify live WebSocket receives computed PlayState yardages.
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
	if msg1.Play != nil {
		t.Fatalf("expected nil Play before selecting course, got %+v", msg1.Play)
	}

	selResp, err := http.Post(srv.URL+"/api/v1/session/course", "application/json", bytes.NewBufferString(`{"courseId":"osm:way:1","jumpToTee":false}`))
	if err != nil {
		t.Fatalf("select course POST: %v", err)
	}
	selResp.Body.Close()
	if selResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from select course, got %d", selResp.StatusCode)
	}

	var msg2 StreamMessage
	if err := wsjson.Read(ctx, conn, &msg2); err != nil {
		t.Fatalf("read ws msg after course select: %v", err)
	}
	if msg2.Play == nil || msg2.Play.HoleNumber != 1 || msg2.Play.Yardage.CenterYards < 350 {
		t.Fatalf("expected Hole 1 play yardage (~365 yd), got %+v", msg2.Play)
	}

	// 3. Switch to Hole 2 and verify immediate WebSocket update.
	holeResp, err := http.Post(srv.URL+"/api/v1/session/hole", "application/json", bytes.NewBufferString(`{"hole":2,"jumpToTee":true}`))
	if err != nil {
		t.Fatalf("select hole POST: %v", err)
	}
	holeResp.Body.Close()
	if holeResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from select hole, got %d", holeResp.StatusCode)
	}

	// Drain until we see Hole 2 (jumpToTee triggers both a sim-fix and session notify).
	foundHole2 := false
	for i := 0; i < 4; i++ {
		var msg StreamMessage
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Fatalf("read ws msg after hole select: %v", err)
		}
		if msg.Play != nil && msg.Play.HoleNumber == 2 && msg.Play.Par == 3 {
			foundHole2 = true
			break
		}
	}
	if !foundHole2 {
		t.Fatal("did not observe Hole 2 update over WebSocket")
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

	// 5. Health endpoint reflects cached tile count and tileSource.
	hResp, err := http.Get(srv.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("health GET: %v", err)
	}
	defer hResp.Body.Close()
	var health HealthResponse
	if err := json.NewDecoder(hResp.Body).Decode(&health); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if health.Status != "ok" || health.CachedTiles != 1 || health.TileSource.Name != "esri" || len(health.TileSources) == 0 {
		t.Fatalf("unexpected health response: %+v", health)
	}

	// 5b. Telemetry HTTP snapshot returns current hole/fix with Cache-Control: no-store.
	tResp, err := http.Get(srv.URL + "/api/v1/telemetry")
	if err != nil {
		t.Fatalf("telemetry GET: %v", err)
	}
	defer tResp.Body.Close()
	if tResp.StatusCode != http.StatusOK || tResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected telemetry status/cache headers: %d %q", tResp.StatusCode, tResp.Header.Get("Cache-Control"))
	}
	var snap StreamMessage
	if err := json.NewDecoder(tResp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode telemetry: %v", err)
	}
	if snap.Type != "telemetry" || snap.Play == nil || snap.Play.HoleNumber != 2 {
		t.Fatalf("unexpected telemetry snapshot: %+v", snap)
	}

	// 6. Manual green pin override updates active course and recalculates yardage.
	ovReq, _ := http.NewRequest(
		http.MethodPut,
		srv.URL+"/api/v1/courses/osm:way:1/overrides",
		bytes.NewBufferString(`{"holeNumber":2,"greenCenter":{"lat":30.2920,"lon":-97.7750}}`),
	)
	ovReq.Header.Set("Content-Type", "application/json")
	ovResp, err := http.DefaultClient.Do(ovReq)
	if err != nil {
		t.Fatalf("override PUT: %v", err)
	}
	defer ovResp.Body.Close()
	if ovResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from override PUT, got %d", ovResp.StatusCode)
	}
	var updatedCourse golf.Course
	if err := json.NewDecoder(ovResp.Body).Decode(&updatedCourse); err != nil {
		t.Fatalf("decode updated course: %v", err)
	}
	if updatedCourse.Holes[1].Green.Center.Lat != 30.2920 {
		t.Fatalf("expected overridden Hole 2 green lat=30.2920, got %+v", updatedCourse.Holes[1].Green.Center)
	}

	// 7. Offline course prefetch downloads bounding-box tiles cleanly.
	pfResp, err := http.Post(srv.URL+"/api/v1/courses/osm:way:1/prefetch", "application/json", bytes.NewBufferString(`{"source":"esri","minZoom":14,"maxZoom":15}`))
	if err != nil {
		t.Fatalf("prefetch POST: %v", err)
	}
	pfResp.Body.Close()
	if pfResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 from prefetch POST, got %d", pfResp.StatusCode)
	}
	prefetchDone := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		stResp, err := http.Get(srv.URL + "/api/v1/courses/osm:way:1/prefetch")
		if err != nil {
			t.Fatalf("prefetch GET: %v", err)
		}
		var st tiles.PrefetchStatus
		_ = json.NewDecoder(stResp.Body).Decode(&st)
		stResp.Body.Close()
		if st.State == "done" {
			if st.Total == 0 || st.Completed != st.Total {
				t.Fatalf("unexpected prefetch done status: %+v", st)
			}
			prefetchDone = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !prefetchDone {
		t.Fatal("timed out waiting for API prefetch job to complete")
	}

	// 8. In offline mode, missing tiles return 404 (so MapLibre overzooms parent tiles instead of turning black)
	// and health caps tileSource.maxZoom to the highest cached zoom in SQLite.
	_ = tileProxy.Close()
	offlineProxy, err := tiles.NewProxy(
		filepath.Join(dir, "tiles.db"),
		map[string]tiles.Source{
			"esri": {Name: "esri", URLTemplate: upstream.URL + "/{z}/{y}/{x}", MaxZoom: 19},
		},
		true,
	)
	if err != nil {
		t.Fatalf("NewProxy offline: %v", err)
	}
	defer offlineProxy.Close()

	offlineSrv := httptest.NewServer(NewServer(sim, offlineProxy, courseStore, osm.NewClient("", "", ""), sess, "esri", nil, nil))
	defer offlineSrv.Close()

	missResp, err := http.Get(offlineSrv.URL + "/api/v1/tiles/esri/18/59868/108642")
	if err != nil {
		t.Fatalf("offline miss GET: %v", err)
	}
	missResp.Body.Close()
	if missResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on uncached offline tile, got %d", missResp.StatusCode)
	}

	ohResp, err := http.Get(offlineSrv.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("offline health GET: %v", err)
	}
	defer ohResp.Body.Close()
	var offlineHealth HealthResponse
	if err := json.NewDecoder(ohResp.Body).Decode(&offlineHealth); err != nil {
		t.Fatalf("decode offline health: %v", err)
	}
	// Earlier tile GET cached z17, while source maxZoom is 19 -> offline mode must cap maxZoom at 17.
	if offlineHealth.TileSource.MaxZoom != 17 {
		t.Fatalf("expected offline TileSource.MaxZoom capped at 17, got %d", offlineHealth.TileSource.MaxZoom)
	}
}

func TestPowerOffRejectedInSimModeAndEnforcesPermissionCheck(t *testing.T) {
	dir := t.TempDir()
	tileProxy, err := tiles.NewProxy(filepath.Join(dir, "tiles.db"), tiles.DefaultSources(), true)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	defer tileProxy.Close()

	sim := gps.NewSimProvider(30.2896, -97.7756)
	apiSrv := NewServer(sim, tileProxy, nil, nil, golf.NewSession(), "esri", nil, nil)
	ts := httptest.NewServer(apiSrv)
	defer ts.Close()

	// Sim mode must never allow poweroff.
	resp, err := http.Post(ts.URL+"/api/v1/system/poweroff", "application/json", nil)
	if err != nil {
		t.Fatalf("poweroff POST (sim): %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 in sim mode, got %d", resp.StatusCode)
	}

	// Simulate Pi hardware: missing sudoers permission must fail loud with 500.
	apiSrv.canPowerOffFn = func() bool { return true }
	apiSrv.powerOffDelay = 0
	apiSrv.powerOffCheckFn = func() error { return context.DeadlineExceeded }
	called := make(chan struct{}, 1)
	apiSrv.powerOffFn = func() error {
		called <- struct{}{}
		return nil
	}

	respFail, err := http.Post(ts.URL+"/api/v1/system/poweroff", "application/json", nil)
	if err != nil {
		t.Fatalf("poweroff POST (unpermitted): %v", err)
	}
	respFail.Body.Close()
	if respFail.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 when sudoers check fails, got %d", respFail.StatusCode)
	}

	// Permitted poweroff returns 202 Accepted and executes powerOffFn asynchronously.
	apiSrv.powerOffCheckFn = func() error { return nil }
	respOK, err := http.Post(ts.URL+"/api/v1/system/poweroff", "application/json", nil)
	if err != nil {
		t.Fatalf("poweroff POST (ok): %v", err)
	}
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d", respOK.StatusCode)
	}

	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("expected powerOffFn to be invoked after 202 Accepted")
	}
}

func TestHotspotUpdateRejectedInSimModeAndEnforcesPermissionCheck(t *testing.T) {
	dir := t.TempDir()
	tileProxy, err := tiles.NewProxy(filepath.Join(dir, "tiles.db"), tiles.DefaultSources(), true)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	defer tileProxy.Close()

	sim := gps.NewSimProvider(30.2896, -97.7756)
	apiSrv := NewServer(sim, tileProxy, nil, nil, golf.NewSession(), "esri", nil, nil)
	ts := httptest.NewServer(apiSrv)
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/system/hotspot-update", "application/json", nil)
	if err != nil {
		t.Fatalf("hotspot-update POST (sim): %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 in sim mode, got %d", resp.StatusCode)
	}

	apiSrv.canHotspotUpdateFn = func() bool { return true }
	apiSrv.hotspotUpdateCheckFn = func() error { return context.DeadlineExceeded }
	started := false
	apiSrv.hotspotUpdateStartFn = func() error {
		started = true
		return nil
	}

	respFail, err := http.Post(ts.URL+"/api/v1/system/hotspot-update", "application/json", nil)
	if err != nil {
		t.Fatalf("hotspot-update POST (unpermitted): %v", err)
	}
	respFail.Body.Close()
	if respFail.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 when sudoers check fails, got %d", respFail.StatusCode)
	}

	apiSrv.hotspotUpdateCheckFn = func() error { return nil }
	respOK, err := http.Post(ts.URL+"/api/v1/system/hotspot-update", "application/json", nil)
	if err != nil {
		t.Fatalf("hotspot-update POST (ok): %v", err)
	}
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusAccepted || !started {
		t.Fatalf("expected 202 Accepted and start invoked, got %d started=%v", respOK.StatusCode, started)
	}
}
