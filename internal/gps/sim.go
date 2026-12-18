package gps

import (
	"context"
	"math"
	"sync"
	"time"
)

// Default Austin, TX golf course (Lions Municipal Golf Course) so dev mode opens on a real fairway.
const (
	DefaultSimLat = 30.2896
	DefaultSimLon = -97.7756
)

// SimProvider is an interactive GPS provider for local development without hardware.
type SimProvider struct {
	mu       sync.RWMutex
	current  Fix
	subs     map[chan Fix]struct{}
	interval time.Duration
}

// NewSimProvider creates a simulator initialized at lat/lon.
func NewSimProvider(lat, lon float64) *SimProvider {
	return &SimProvider{
		current: Fix{
			Timestamp:  time.Now().UTC(),
			Lat:        lat,
			Lon:        lon,
			AccuracyM:  1.8,
			FixMode:    3,
			Satellites: 12,
			Simulated:  true,
		},
		subs:     make(map[chan Fix]struct{}),
		interval: time.Second,
	}
}

func (s *SimProvider) Mode() string { return "sim" }

func (s *SimProvider) Latest() Fix {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

// SetFix moves the simulated cart to a new position and notifies subscribers immediately.
// If heading is nil, bearing is derived from the previous position when the cart moved.
func (s *SimProvider) SetFix(lat, lon float64, heading *float64, speedMps float64) Fix {
	s.mu.Lock()
	prev := s.current
	hdg := prev.HeadingDeg
	if heading != nil {
		hdg = normalizeBearing(*heading)
	} else if prev.Lat != lat || prev.Lon != lon {
		hdg = initialBearing(prev.Lat, prev.Lon, lat, lon)
	}

	next := Fix{
		Timestamp:  time.Now().UTC(),
		Lat:        lat,
		Lon:        lon,
		SpeedMps:   speedMps,
		HeadingDeg: hdg,
		AccuracyM:  1.8,
		FixMode:    3,
		Satellites: 12,
		Simulated:  true,
	}
	s.current = next

	targets := make([]chan Fix, 0, len(s.subs))
	for ch := range s.subs {
		targets = append(targets, ch)
	}
	s.mu.Unlock()

	for _, ch := range targets {
		select {
		case ch <- next:
		default:
			// Drop stale frame if subscriber is backed up.
		}
	}
	return next
}

// Subscribe returns a channel receiving immediate updates and a 1 Hz heartbeat until ctx cancels.
func (s *SimProvider) Subscribe(ctx context.Context) <-chan Fix {
	ch := make(chan Fix, 8)

	s.mu.Lock()
	s.subs[ch] = struct{}{}
	initial := s.current
	interval := s.interval
	s.mu.Unlock()

	ch <- initial

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		defer func() {
			s.mu.Lock()
			delete(s.subs, ch)
			s.mu.Unlock()
			close(ch)
		}()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				fix := s.Latest()
				fix.Timestamp = time.Now().UTC()
				select {
				case ch <- fix:
				default:
				}
			}
		}
	}()

	return ch
}

func normalizeBearing(deg float64) float64 {
	r := math.Mod(deg, 360)
	if r < 0 {
		r += 360
	}
	return r
}

func initialBearing(lat1, lon1, lat2, lon2 float64) float64 {
	p1 := lat1 * math.Pi / 180
	p2 := lat2 * math.Pi / 180
	dLon := (lon2 - lon1) * math.Pi / 180
	y := math.Sin(dLon) * math.Cos(p2)
	x := math.Cos(p1)*math.Sin(p2) - math.Sin(p1)*math.Cos(p2)*math.Cos(dLon)
	return normalizeBearing(math.Atan2(y, x) * 180 / math.Pi)
}
