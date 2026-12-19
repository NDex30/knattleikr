package gps

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"sync"
	"time"
)

const (
	DefaultGPSDAddr = "127.0.0.1:2947"

	// Deadband threshold when cart is stationary to prevent ±1 yd HUD flicker while parked at the ball.
	stationarySpeedMps = 0.5
	stationaryDriftM   = 1.2
)

// GPSDProvider streams live GNSS fixes from a local gpsd daemon over TCP JSON.
type GPSDProvider struct {
	addr   string
	logger *slog.Logger

	mu      sync.RWMutex
	current Fix
	subs    map[chan Fix]struct{}

	// Internal reconnect timing (overridable in tests).
	reconnectMin time.Duration
	reconnectMax time.Duration
	readTimeout  time.Duration
}

// NewGPSDProvider starts a background gpsd TCP reader that auto-reconnects until ctx cancels.
func NewGPSDProvider(ctx context.Context, addr string, logger *slog.Logger) *GPSDProvider {
	if addr == "" {
		addr = DefaultGPSDAddr
	}
	if logger == nil {
		logger = slog.Default()
	}

	p := &GPSDProvider{
		addr:         addr,
		logger:       logger,
		subs:         make(map[chan Fix]struct{}),
		reconnectMin: time.Second,
		reconnectMax: 5 * time.Second,
		readTimeout:  12 * time.Second,
	}
	go p.run(ctx)
	return p
}

func (p *GPSDProvider) Mode() string { return "gpsd" }

func (p *GPSDProvider) Latest() Fix {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.current
}

func (p *GPSDProvider) Subscribe(ctx context.Context) <-chan Fix {
	ch := make(chan Fix, 8)

	p.mu.Lock()
	p.subs[ch] = struct{}{}
	initial := p.current
	p.mu.Unlock()

	ch <- initial

	go func() {
		<-ctx.Done()
		p.mu.Lock()
		delete(p.subs, ch)
		p.mu.Unlock()
		close(ch)
	}()

	return ch
}

func (p *GPSDProvider) broadcast(fix Fix) {
	p.mu.Lock()
	p.current = fix
	targets := make([]chan Fix, 0, len(p.subs))
	for ch := range p.subs {
		targets = append(targets, ch)
	}
	p.mu.Unlock()

	for _, ch := range targets {
		select {
		case ch <- fix:
		default:
		}
	}
}

func (p *GPSDProvider) markLostFix() {
	p.mu.RLock()
	cur := p.current
	p.mu.RUnlock()

	if cur.FixMode == 0 && !cur.Timestamp.IsZero() {
		return
	}
	cur.Timestamp = time.Now().UTC()
	cur.FixMode = 0
	cur.Satellites = 0
	cur.SpeedMps = 0
	p.broadcast(cur)
}

func (p *GPSDProvider) run(ctx context.Context) {
	backoff := p.reconnectMin
	for {
		if ctx.Err() != nil {
			return
		}

		err := p.streamOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		p.logger.Warn("gpsd connection lost; reconnecting", "addr", p.addr, "err", err, "retryIn", backoff)
		p.markLostFix()

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > p.reconnectMax {
			backoff = p.reconnectMax
		}
	}
}

type gpsdHeader struct {
	Class string `json:"class"`
}

type gpsdTPV struct {
	Mode  int     `json:"mode"`
	Time  string  `json:"time"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Speed float64 `json:"speed"`
	Track float64 `json:"track"`
	EPX   float64 `json:"epx"`
	EPY   float64 `json:"epy"`
}

type gpsdSKY struct {
	USat       int             `json:"uSat"`
	HDOP       float64         `json:"hdop"`
	Satellites []gpsdSatellite `json:"satellites"`
}

type gpsdSatellite struct {
	Used bool `json:"used"`
}

func (p *GPSDProvider) streamOnce(ctx context.Context) error {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", p.addr)
	if err != nil {
		return fmt.Errorf("dial gpsd: %w", err)
	}

	// Ensure context cancellation unblocks any pending read immediately.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	defer conn.Close()

	if _, err := conn.Write([]byte("?WATCH={\"enable\":true,\"json\":true}\n")); err != nil {
		return fmt.Errorf("write WATCH: %w", err)
	}
	p.logger.Info("connected to gpsd", "addr", p.addr)

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)

	var (
		lastSats int
		lastHDOP float64
	)

	for {
		_ = conn.SetReadDeadline(time.Now().Add(p.readTimeout))
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return err
			}
			return fmt.Errorf("gpsd closed connection")
		}

		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var hdr gpsdHeader
		if err := json.Unmarshal(line, &hdr); err != nil {
			continue
		}

		switch hdr.Class {
		case "SKY":
			var sky gpsdSKY
			if err := json.Unmarshal(line, &sky); err != nil {
				continue
			}
			if sky.HDOP > 0 {
				lastHDOP = sky.HDOP
			}
			if sky.USat > 0 {
				lastSats = sky.USat
			} else if len(sky.Satellites) > 0 {
				used := 0
				for _, sat := range sky.Satellites {
					if sat.Used {
						used++
					}
				}
				lastSats = used
			}

		case "TPV":
			var tpv gpsdTPV
			if err := json.Unmarshal(line, &tpv); err != nil {
				continue
			}

			ts := time.Now().UTC()
			if tpv.Time != "" {
				if parsed, err := time.Parse(time.RFC3339Nano, tpv.Time); err == nil {
					ts = parsed.UTC()
				}
			}

			fixMode := tpv.Mode
			if fixMode < 2 {
				fixMode = 0
			}

			accM := 0.0
			if tpv.EPX > 0 || tpv.EPY > 0 {
				accM = math.Hypot(tpv.EPX, tpv.EPY)
			} else if lastHDOP > 0 {
				accM = lastHDOP * 2.5
			}

			prev := p.Latest()
			lat, lon := tpv.Lat, tpv.Lon
			heading := normalizeBearing(tpv.Track)

			// Apply stationary jitter deadband so yardages don't flicker while parked at the ball.
			if fixMode >= 2 && prev.FixMode >= 2 && tpv.Speed < stationarySpeedMps {
				if approxDistMeters(prev.Lat, prev.Lon, lat, lon) < stationaryDriftM {
					lat = prev.Lat
					lon = prev.Lon
					if tpv.Track == 0 {
						heading = prev.HeadingDeg
					}
				}
			}

			p.broadcast(Fix{
				Timestamp:  ts,
				Lat:        lat,
				Lon:        lon,
				SpeedMps:   tpv.Speed,
				HeadingDeg: heading,
				AccuracyM:  accM,
				FixMode:    fixMode,
				Satellites: lastSats,
				Simulated:  false,
			})
		}
	}
}

func approxDistMeters(lat1, lon1, lat2, lon2 float64) float64 {
	const earthR = 6371008.8
	dLat := (lat2 - lat1) * math.Pi / 180
	dLon := (lon2 - lon1) * math.Pi / 180
	avgLat := (lat1 + lat2) * 0.5 * math.Pi / 180
	x := dLon * math.Cos(avgLat) * earthR
	y := dLat * earthR
	return math.Hypot(x, y)
}
