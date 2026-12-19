package tiles

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// BBox is a geographic bounding box in decimal degrees.
type BBox struct {
	MinLat float64
	MinLon float64
	MaxLat float64
	MaxLon float64
}

// TileCoord identifies a single XYZ raster tile.
type TileCoord struct {
	Z, X, Y int
}

// PrefetchStatus tracks progress of an offline tile pre-fetch job.
type PrefetchStatus struct {
	CourseID   string    `json:"courseId"`
	Source     string    `json:"source"`
	State      string    `json:"state"` // "idle", "running", "done", "canceled", "error"
	MinZoom    int       `json:"minZoom"`
	MaxZoom    int       `json:"maxZoom"`
	Total      int       `json:"total"`
	Completed  int       `json:"completed"`
	Skipped    int       `json:"skipped"`
	Failed     int       `json:"failed"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
}

// LatLonToTile converts WGS84 (lat, lon) to Web Mercator XYZ tile coordinates at zoom z.
func LatLonToTile(lat, lon float64, z int) (int, int) {
	if lat > 85.05112878 {
		lat = 85.05112878
	}
	if lat < -85.05112878 {
		lat = -85.05112878
	}
	n := float64(int(1) << z)
	x := int(math.Floor((lon + 180.0) / 360.0 * n))
	latRad := lat * math.Pi / 180.0
	y := int(math.Floor((1.0 - math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi) / 2.0 * n))

	limit := (1 << z) - 1
	if x < 0 {
		x = 0
	} else if x > limit {
		x = limit
	}
	if y < 0 {
		y = 0
	} else if y > limit {
		y = limit
	}
	return x, y
}

// EnumerateTiles returns all XYZ tiles covering bbox (with padDeg margin) across [minZ, maxZ].
func EnumerateTiles(bbox BBox, padDeg float64, minZ, maxZ int) []TileCoord {
	if minZ < 0 {
		minZ = 0
	}
	if maxZ < minZ {
		return nil
	}
	b := BBox{
		MinLat: bbox.MinLat - padDeg,
		MinLon: bbox.MinLon - padDeg,
		MaxLat: bbox.MaxLat + padDeg,
		MaxLon: bbox.MaxLon + padDeg,
	}

	var coords []TileCoord
	for z := minZ; z <= maxZ; z++ {
		// Note: in XYZ tiles, north (MaxLat) has smaller Y than south (MinLat).
		xMin, yMin := LatLonToTile(b.MaxLat, b.MinLon, z)
		xMax, yMax := LatLonToTile(b.MinLat, b.MaxLon, z)
		for x := xMin; x <= xMax; x++ {
			for y := yMin; y <= yMax; y++ {
				coords = append(coords, TileCoord{Z: z, X: x, Y: y})
			}
		}
	}
	return coords
}

// Prefetcher manages background offline tile downloads for saved courses.
type Prefetcher struct {
	proxy   *Proxy
	workers int

	mu   sync.RWMutex
	jobs map[string]*prefetchJob
}

type prefetchJob struct {
	status PrefetchStatus
	cancel context.CancelFunc
}

func NewPrefetcher(proxy *Proxy, workers int) *Prefetcher {
	if workers <= 0 {
		workers = 4
	}
	return &Prefetcher{
		proxy:   proxy,
		workers: workers,
		jobs:    make(map[string]*prefetchJob),
	}
}

// Start launches (or replaces) a background tile prefetch job for courseID.
// Safety cap prevents accidentally downloading an entire state if given a huge bbox.
func (pf *Prefetcher) Start(courseID, sourceName string, bbox BBox, minZ, maxZ int) (PrefetchStatus, error) {
	if pf.proxy.Offline() {
		return PrefetchStatus{}, errors.New("cannot prefetch tiles in offline mode")
	}
	src, ok := pf.proxy.Source(sourceName)
	if !ok {
		return PrefetchStatus{}, ErrUnknownSource
	}
	if src.LocalOnly {
		return PrefetchStatus{}, errors.New("local mbtiles source is already offline")
	}
	if minZ < 10 {
		minZ = 14
	}
	if maxZ <= 0 || maxZ > src.MaxZoom {
		maxZ = src.MaxZoom
	}
	if maxZ < minZ {
		minZ = maxZ
	}

	// ~150m padding around the course boundary so panning slightly off-edge stays crisp.
	coords := EnumerateTiles(bbox, 0.0014, minZ, maxZ)
	const maxAllowedTiles = 3500
	if len(coords) == 0 {
		return PrefetchStatus{}, errors.New("no tiles to download for course bounds")
	}
	if len(coords) > maxAllowedTiles {
		return PrefetchStatus{}, fmt.Errorf("tile count %d exceeds safety cap (%d); reduce maxZoom", len(coords), maxAllowedTiles)
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &prefetchJob{
		status: PrefetchStatus{
			CourseID:  courseID,
			Source:    sourceName,
			State:     "running",
			MinZoom:   minZ,
			MaxZoom:   maxZ,
			Total:     len(coords),
			StartedAt: time.Now().UTC(),
		},
		cancel: cancel,
	}

	pf.mu.Lock()
	if prev, exists := pf.jobs[courseID]; exists && prev.cancel != nil {
		prev.cancel()
	}
	pf.jobs[courseID] = job
	initial := job.status
	pf.mu.Unlock()

	go pf.run(ctx, job, coords)
	return initial, nil
}

func (pf *Prefetcher) Status(courseID string) PrefetchStatus {
	pf.mu.RLock()
	defer pf.mu.RUnlock()
	if job, ok := pf.jobs[courseID]; ok {
		return job.status
	}
	return PrefetchStatus{CourseID: courseID, State: "idle"}
}

func (pf *Prefetcher) Cancel(courseID string) {
	pf.mu.Lock()
	job, ok := pf.jobs[courseID]
	if ok && job.cancel != nil {
		job.cancel()
	}
	pf.mu.Unlock()
}

func (pf *Prefetcher) run(ctx context.Context, job *prefetchJob, coords []TileCoord) {
	workCh := make(chan TileCoord, len(coords))
	for _, c := range coords {
		workCh <- c
	}
	close(workCh)

	var wg sync.WaitGroup
	for i := 0; i < pf.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for coord := range workCh {
				if ctx.Err() != nil {
					return
				}
				cached, err := pf.proxy.HasCached(ctx, job.status.Source, coord.Z, coord.X, coord.Y)
				if err == nil && cached {
					pf.mu.Lock()
					job.status.Completed++
					job.status.Skipped++
					pf.mu.Unlock()
					continue
				}

				_, fetchErr := pf.proxy.Get(ctx, job.status.Source, coord.Z, coord.X, coord.Y)
				pf.mu.Lock()
				job.status.Completed++
				if fetchErr != nil && !errors.Is(fetchErr, ErrTileNotFound) {
					job.status.Failed++
					if job.status.Error == "" {
						job.status.Error = fetchErr.Error()
					}
				}
				pf.mu.Unlock()
			}
		}()
	}

	wg.Wait()

	pf.mu.Lock()
	job.status.FinishedAt = time.Now().UTC()
	if ctx.Err() != nil {
		job.status.State = "canceled"
	} else if job.status.Failed > 0 && job.status.Failed == job.status.Total {
		job.status.State = "error"
	} else {
		job.status.State = "done"
	}
	pf.mu.Unlock()
}
