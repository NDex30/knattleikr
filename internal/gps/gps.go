package gps

import (
	"context"
	"time"
)

// Fix represents a single GNSS position reading.
type Fix struct {
	Timestamp  time.Time `json:"timestamp"`
	Lat        float64   `json:"lat"`
	Lon        float64   `json:"lon"`
	SpeedMps   float64   `json:"speedMps"`
	HeadingDeg float64   `json:"headingDeg"`
	AccuracyM  float64   `json:"accuracyM"`
	FixMode    int       `json:"fixMode"` // 0=none, 2=2D, 3=3D
	Satellites int       `json:"satellites"`
	Simulated  bool      `json:"simulated"`
}

// Provider streams GNSS fixes to subscribers.
type Provider interface {
	Mode() string
	Latest() Fix
	Subscribe(ctx context.Context) <-chan Fix
}
