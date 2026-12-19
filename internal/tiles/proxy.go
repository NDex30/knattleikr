package tiles

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrUnknownSource = errors.New("unknown tile source")
	ErrInvalidCoord  = errors.New("invalid tile coordinates")
	ErrTileNotFound  = errors.New("tile not found")
)

// Source describes a raster tile source (either upstream XYZ or local MBTiles).
type Source struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	URLTemplate string `json:"-"` // Supports {z}, {x}, {y}
	Attribution string `json:"attribution"`
	MinZoom     int    `json:"minZoom"`
	MaxZoom     int    `json:"maxZoom"`
	LocalOnly   bool   `json:"localOnly"`
}

// DefaultSources returns built-in satellite tile sources.
// USGS National Map Imagery is public domain (US coverage, native tiles up to z16).
// Esri World Imagery provides higher native zoom (up to z19) for sharper green/bunker detail.
func DefaultSources() map[string]Source {
	return map[string]Source{
		"usgs": {
			Name:        "usgs",
			Label:       "USGS National Map (z16)",
			URLTemplate: "https://basemap.nationalmap.gov/arcgis/rest/services/USGSImageryOnly/MapServer/tile/{z}/{y}/{x}",
			Attribution: "USGS National Map Imagery",
			MinZoom:     0,
			MaxZoom:     16,
		},
		"esri": {
			Name:        "esri",
			Label:       "Esri World Imagery (z19)",
			URLTemplate: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}",
			Attribution: "Esri World Imagery",
			MinZoom:     0,
			MaxZoom:     19,
		},
	}
}

// Tile holds cached or fetched raster tile bytes.
type Tile struct {
	Data        []byte
	ContentType string
	CacheStatus string // HIT, MISS, OFFLINE, or MBTILES
}

// Proxy serves raster tiles from local MBTiles archives or a local SQLite cache,
// falling back to upstream XYZ servers when online.
type Proxy struct {
	db      *sql.DB
	mu      sync.RWMutex
	sources map[string]Source
	mbtiles map[string]*MBTilesSource
	client  *http.Client
	offline bool
}

// NewProxy opens (or creates) the SQLite tile cache at dbPath.
func NewProxy(dbPath string, sources map[string]Source, offline bool) (*Proxy, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create tile db dir: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open tile db: %w", err)
	}
	// SQLite allows one writer at a time; a single pooled connection avoids SQLITE_BUSY under concurrent tile loads.
	db.SetMaxOpenConns(1)

	schema := `
	PRAGMA journal_mode = WAL;
	PRAGMA synchronous = NORMAL;
	CREATE TABLE IF NOT EXISTS tiles (
		source       TEXT    NOT NULL,
		z            INTEGER NOT NULL,
		x            INTEGER NOT NULL,
		y            INTEGER NOT NULL,
		content_type TEXT    NOT NULL,
		data         BLOB    NOT NULL,
		fetched_at   INTEGER NOT NULL,
		PRIMARY KEY (source, z, x, y)
	);`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init tile schema: %w", err)
	}

	if sources == nil {
		sources = DefaultSources()
	}

	copied := make(map[string]Source, len(sources))
	for k, v := range sources {
		if v.Label == "" {
			v.Label = v.Name
		}
		copied[k] = v
	}

	return &Proxy{
		db:      db,
		sources: copied,
		mbtiles: make(map[string]*MBTilesSource),
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
		offline: offline,
	}, nil
}

func (p *Proxy) Close() error {
	p.mu.Lock()
	for _, mb := range p.mbtiles {
		_ = mb.Close()
	}
	p.mbtiles = nil
	p.mu.Unlock()
	return p.db.Close()
}

// RegisterMBTiles opens a local .mbtiles archive and registers it under name.
func (p *Proxy) RegisterMBTiles(name, path string) (Source, error) {
	mb, err := OpenMBTiles(name, path)
	if err != nil {
		return Source{}, err
	}
	info := mb.Info()

	p.mu.Lock()
	if prev, ok := p.mbtiles[name]; ok {
		_ = prev.Close()
	}
	p.mbtiles[name] = mb
	p.sources[name] = info
	p.mu.Unlock()
	return info, nil
}

// LoadMBTilesDir scans dir for *.mbtiles files and registers each as "local:<stem>".
// Missing directories are ignored cleanly.
func (p *Proxy) LoadMBTilesDir(dir string) ([]Source, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read mbtiles dir: %w", err)
	}

	var loaded []Source
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".mbtiles") {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		srcName := "local-" + sanitizeSourceName(stem)
		info, err := p.RegisterMBTiles(srcName, filepath.Join(dir, entry.Name()))
		if err != nil {
			return loaded, err
		}
		loaded = append(loaded, info)
	}
	return loaded, nil
}

func sanitizeSourceName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "mbtiles"
	}
	return out
}

func (p *Proxy) Offline() bool {
	return p.offline
}

// Source looks up a configured tile source by name.
func (p *Proxy) Source(name string) (Source, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	src, ok := p.sources[name]
	return src, ok
}

// Sources returns all registered tile sources sorted cleanly (local MBTiles first, then remote).
func (p *Proxy) Sources() []Source {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]Source, 0, len(p.sources))
	for _, s := range p.sources {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LocalOnly != out[j].LocalOnly {
			return out[i].LocalOnly
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// HasCached checks whether an upstream tile is already present in local SQLite cache.
func (p *Proxy) HasCached(ctx context.Context, sourceName string, z, x, y int) (bool, error) {
	var exists int
	err := p.db.QueryRowContext(
		ctx,
		`SELECT 1 FROM tiles WHERE source = ? AND z = ? AND x = ? AND y = ?`,
		sourceName, z, x, y,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// Count returns the total number of cached tiles in SQLite.
func (p *Proxy) Count(ctx context.Context) (int64, error) {
	var n int64
	err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tiles`).Scan(&n)
	return n, err
}

// MaxCachedZoom returns the highest cached zoom level in SQLite for sourceName.
func (p *Proxy) MaxCachedZoom(ctx context.Context, sourceName string) (int, bool) {
	var maxZ sql.NullInt64
	err := p.db.QueryRowContext(ctx, `SELECT MAX(z) FROM tiles WHERE source = ?`, sourceName).Scan(&maxZ)
	if err != nil || !maxZ.Valid {
		return 0, false
	}
	return int(maxZ.Int64), true
}

// Get returns a tile from a registered MBTiles archive or local SQLite cache,
// fetching and caching from upstream if online.
func (p *Proxy) Get(ctx context.Context, sourceName string, z, x, y int) (Tile, error) {
	p.mu.RLock()
	src, ok := p.sources[sourceName]
	mb := p.mbtiles[sourceName]
	p.mu.RUnlock()
	if !ok {
		return Tile{}, ErrUnknownSource
	}
	if !validCoord(z, x, y) {
		return Tile{}, ErrInvalidCoord
	}
	if src.MaxZoom > 0 && z > src.MaxZoom {
		return Tile{CacheStatus: "MISS"}, ErrTileNotFound
	}
	if mb != nil {
		return mb.Get(ctx, z, x, y)
	}

	var data []byte
	var contentType string
	err := p.db.QueryRowContext(
		ctx,
		`SELECT data, content_type FROM tiles WHERE source = ? AND z = ? AND x = ? AND y = ?`,
		sourceName, z, x, y,
	).Scan(&data, &contentType)
	if err == nil {
		return Tile{
			Data:        data,
			ContentType: contentType,
			CacheStatus: "HIT",
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Tile{}, fmt.Errorf("query tile cache: %w", err)
	}

	if p.offline {
		return Tile{CacheStatus: "OFFLINE"}, ErrTileNotFound
	}

	url := expandTemplate(src.URLTemplate, z, x, y)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Tile{}, fmt.Errorf("build upstream request: %w", err)
	}
	req.Header.Set("User-Agent", "knattleikr/0.1 (personal golf GPS dashboard)")

	resp, err := p.client.Do(req)
	if err != nil {
		return Tile{}, fmt.Errorf("fetch upstream tile: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent {
		return Tile{CacheStatus: "MISS"}, ErrTileNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return Tile{}, fmt.Errorf("upstream status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20)) // 4 MiB safety cap per tile
	if err != nil {
		return Tile{}, fmt.Errorf("read upstream tile: %w", err)
	}
	if len(body) == 0 {
		return Tile{CacheStatus: "MISS"}, ErrTileNotFound
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(body)
	}
	// Do not cache XML/HTML error pages disguised as 200 OK by ArcGIS servers.
	if !strings.HasPrefix(ct, "image/") {
		return Tile{CacheStatus: "MISS"}, ErrTileNotFound
	}

	_, err = p.db.ExecContext(
		ctx,
		`INSERT OR REPLACE INTO tiles (source, z, x, y, content_type, data, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sourceName, z, x, y, ct, body, time.Now().Unix(),
	)
	if err != nil {
		return Tile{}, fmt.Errorf("store tile cache: %w", err)
	}

	return Tile{
		Data:        body,
		ContentType: ct,
		CacheStatus: "MISS",
	}, nil
}

func validCoord(z, x, y int) bool {
	if z < 0 || z > 22 {
		return false
	}
	limit := 1 << z
	return x >= 0 && x < limit && y >= 0 && y < limit
}

func expandTemplate(tmpl string, z, x, y int) string {
	r := strings.NewReplacer(
		"{z}", strconv.Itoa(z),
		"{x}", strconv.Itoa(x),
		"{y}", strconv.Itoa(y),
	)
	return r.Replace(tmpl)
}
