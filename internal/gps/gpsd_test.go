package gps

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGPSDProviderParsesSKYTPVDeadbandAndReconnects(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock gpsd: %v", err)
	}
	defer ln.Close()

	var watchReceived atomic.Bool
	var connCount atomic.Int32

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			n := connCount.Add(1)
			go func(c net.Conn, attempt int32) {
				defer c.Close()
				r := bufio.NewReader(c)
				line, err := r.ReadString('\n')
				if err == nil && strings.Contains(line, `"enable":true`) && strings.Contains(line, `"json":true`) {
					watchReceived.Store(true)
				}

				if attempt == 1 {
					// Send SKY + initial 3D TPV + tiny stationary jitter (<1.2m) + real movement (>1.2m), then drop connection.
					fmt.Fprintln(c, `{"class":"SKY","hdop":0.9,"satellites":[{"used":true},{"used":true},{"used":false},{"used":true}]}`)
					fmt.Fprintln(c, `{"class":"TPV","mode":3,"time":"2026-12-19T02:00:00Z","lat":30.136600,"lon":-97.786900,"speed":0.1,"track":180.0,"epx":1.2,"epy":1.6}`)
					time.Sleep(25 * time.Millisecond)
					// 0.000003 deg lat ≈ 0.33m drift while stationary -> must be held by deadband.
					fmt.Fprintln(c, `{"class":"TPV","mode":3,"time":"2026-12-19T02:00:01Z","lat":30.136603,"lon":-97.786900,"speed":0.1,"track":182.0,"epx":1.2,"epy":1.6}`)
					time.Sleep(25 * time.Millisecond)
					// Real movement (~55m north) -> must emit fresh coordinates.
					fmt.Fprintln(c, `{"class":"TPV","mode":3,"time":"2026-12-19T02:00:02Z","lat":30.137100,"lon":-97.786900,"speed":4.2,"track":5.0,"epx":1.0,"epy":1.0}`)
					time.Sleep(25 * time.Millisecond)
					return // drop TCP connection to test lost-fix + reconnect
				}

				// Second connection after auto-reconnect.
				fmt.Fprintln(c, `{"class":"SKY","uSat":11,"hdop":0.8}`)
				fmt.Fprintln(c, `{"class":"TPV","mode":3,"time":"2026-12-19T02:00:05Z","lat":30.137500,"lon":-97.786500,"speed":3.0,"track":45.0,"epx":0.9,"epy":1.2}`)
				time.Sleep(500 * time.Millisecond)
			}(conn, n)
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	discardLogger := slog.New(slog.NewTextHandler(io.Discard, nil))
	provider := &GPSDProvider{
		addr:         ln.Addr().String(),
		logger:       discardLogger,
		subs:         make(map[chan Fix]struct{}),
		reconnectMin: 40 * time.Millisecond,
		reconnectMax: 100 * time.Millisecond,
		readTimeout:  2 * time.Second,
	}
	go provider.run(ctx)

	ch := provider.Subscribe(ctx)

	waitFor := func(desc string, pred func(Fix) bool) Fix {
		deadline := time.After(3 * time.Second)
		for {
			select {
			case f := <-ch:
				if pred(f) {
					return f
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %s (latest=%+v)", desc, provider.Latest())
			}
		}
	}

	// 1. Initial 3D fix parsed cleanly (3 used sats, hypot(1.2, 1.6) = 2.0m accuracy).
	f1 := waitFor("initial 3D fix", func(f Fix) bool {
		return f.FixMode == 3 && f.Lat == 30.136600
	})
	if !watchReceived.Load() {
		t.Fatal("expected ?WATCH JSON command to be sent to gpsd")
	}
	if f1.Simulated || f1.Satellites != 3 || math.Abs(f1.AccuracyM-2.0) > 0.01 {
		t.Fatalf("unexpected initial fix fields: %+v", f1)
	}

	// 2. Stationary jitter tick (02:00:01Z) must hold exact prior lat/lon via deadband.
	f2 := waitFor("deadband stationary tick", func(f Fix) bool {
		return f.Timestamp.Second() == 1
	})
	if f2.Lat != 30.136600 || f2.Lon != -97.786900 {
		t.Fatalf("expected stationary deadband to hold (30.136600, -97.786900), got (%.6f, %.6f)", f2.Lat, f2.Lon)
	}

	// 3. Moving fix updates immediately.
	f3 := waitFor("moving fix", func(f Fix) bool {
		return f.Lat == 30.137100
	})
	if f3.SpeedMps != 4.2 {
		t.Fatalf("expected speed 4.2 m/s, got %+v", f3)
	}

	// 4. Connection drop marks lost fix (FixMode=0), then auto-reconnect recovers with 11 sats.
	waitFor("lost fix on disconnect", func(f Fix) bool {
		return f.FixMode == 0 && f.Lat == 30.137100
	})
	fRec := waitFor("reconnected 3D fix", func(f Fix) bool {
		return f.FixMode == 3 && f.Lat == 30.137500
	})
	if fRec.Satellites != 11 {
		t.Fatalf("expected 11 sats after reconnect, got %+v", fRec)
	}
}
