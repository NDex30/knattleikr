package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// PinReader reads a digital GPIO line state (0 or 1).
type PinReader interface {
	Read(ctx context.Context) (int, error)
}

// GPIODReader polls a GPIO line using standard Linux libgpiod CLI tools (`gpiofind` + `gpioget`),
// avoiding kernel-version-specific gpiochip numbering differences across Raspberry Pi 4 and Pi 5.
type GPIODReader struct {
	chip string
	line string
}

func NewGPIODReader(ctx context.Context, chip, line, pinName string) (*GPIODReader, error) {
	if chip == "" || line == "" {
		out, err := exec.CommandContext(ctx, "gpiofind", pinName).Output()
		if err != nil {
			return nil, fmt.Errorf("gpiofind %q failed (is gpiod installed?): %w", pinName, err)
		}
		fields := strings.Fields(string(out))
		if len(fields) != 2 {
			return nil, fmt.Errorf("unexpected gpiofind output %q", strings.TrimSpace(string(out)))
		}
		chip, line = fields[0], fields[1]
	}
	return &GPIODReader{chip: chip, line: line}, nil
}

func (g *GPIODReader) Read(ctx context.Context) (int, error) {
	// Works with libgpiod v1 (`gpioget gpiochipX N`) and v2 (`gpioget --numeric -c gpiochipX N`).
	out, err := exec.CommandContext(ctx, "gpioget", g.chip, g.line).Output()
	if err != nil {
		out, err = exec.CommandContext(ctx, "gpioget", "--numeric", "-c", g.chip, g.line).Output()
		if err != nil {
			return 0, fmt.Errorf("gpioget %s %s: %w", g.chip, g.line, err)
		}
	}
	raw := strings.TrimSpace(string(out))
	// Handle formats like "1", "0", or `"27"=active`.
	if strings.Contains(raw, "=") {
		parts := strings.SplitN(raw, "=", 2)
		raw = strings.TrimSpace(parts[1])
	}
	switch strings.ToLower(raw) {
	case "1", "active":
		return 1, nil
	case "0", "inactive":
		return 0, nil
	}
	val, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parse gpioget output %q: %w", raw, err)
	}
	return val, nil
}

// Config governs ignition debounce behavior.
type Config struct {
	ActiveHigh    bool
	Debounce      time.Duration
	PollInterval  time.Duration
	RequireSeenOn bool
}

// Monitor watches ignition state and invokes onShutdown once the key stays OFF for cfg.Debounce.
func Monitor(ctx context.Context, reader PinReader, cfg Config, logger *slog.Logger, onShutdown func(context.Context) error) error {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 250 * time.Millisecond
	}
	if cfg.Debounce <= 0 {
		cfg.Debounce = 4 * time.Second
	}

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	seenOn := !cfg.RequireSeenOn
	var offSince time.Time

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			val, err := reader.Read(ctx)
			if err != nil {
				logger.Warn("gpio read failed", "err", err)
				continue
			}

			keyOn := (val != 0) == cfg.ActiveHigh
			if keyOn {
				if !seenOn {
					logger.Info("ignition ON detected; armed for key-off shutdown")
				}
				seenOn = true
				if !offSince.IsZero() {
					logger.Info("ignition restored during debounce; canceling shutdown countdown")
					offSince = time.Time{}
				}
				continue
			}

			if !seenOn {
				// Prevent boot loops if GPIO 27 is unwired/floating while bench testing.
				continue
			}

			if offSince.IsZero() {
				offSince = time.Now()
				logger.Info("ignition OFF detected; starting debounce", "debounce", cfg.Debounce)
				continue
			}

			if time.Since(offSince) >= cfg.Debounce {
				logger.Info("ignition remained OFF past debounce; triggering safe poweroff")
				return onShutdown(ctx)
			}
		}
	}
}

func main() {
	var (
		pinName       = flag.String("pin", "GPIO27", "GPIO line name resolved via gpiofind")
		chip          = flag.String("chip", "", "optional explicit gpiochip (e.g. gpiochip0 or gpiochip4)")
		line          = flag.String("line", "", "optional explicit GPIO line number (e.g. 27)")
		activeHigh    = flag.Bool("active-high", true, "true if key ON reads 1 (HIGH); set false if PC817 output is inverted")
		debounce      = flag.Duration("debounce", 4*time.Second, "duration ignition must stay OFF before poweroff")
		pollInterval  = flag.Duration("poll", 250*time.Millisecond, "GPIO polling interval")
		requireSeenOn = flag.Bool("require-seen-on", true, "require seeing ignition ON once before arming (prevents unwired boot loops)")
		dryRun        = flag.Bool("dry-run", false, "log shutdown instead of running systemctl poweroff")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	reader, err := NewGPIODReader(ctx, *chip, *line, *pinName)
	if err != nil {
		logger.Error("failed to initialize GPIO reader", "err", err)
		os.Exit(1)
	}

	logger.Info("knattleikr-powerd started",
		"chip", reader.chip,
		"line", reader.line,
		"activeHigh", *activeHigh,
		"debounce", *debounce,
		"requireSeenOn", *requireSeenOn,
		"dryRun", *dryRun,
	)

	cfg := Config{
		ActiveHigh:    *activeHigh,
		Debounce:      *debounce,
		PollInterval:  *pollInterval,
		RequireSeenOn: *requireSeenOn,
	}

	err = Monitor(ctx, reader, cfg, logger, func(ctx context.Context) error {
		if *dryRun {
			logger.Info("DRY RUN: would execute `systemctl poweroff` now")
			return nil
		}
		return exec.CommandContext(ctx, "systemctl", "poweroff").Run()
	})
	if err != nil {
		logger.Error("poweroff failed", "err", err)
		os.Exit(1)
	}
}
