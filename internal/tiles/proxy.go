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
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrUnknownSource = errors.New("unknown tile source")
	ErrInvalidCoord  = errors.New("invalid tile coordinates")
	ErrTileNotFound  = errors.New("tile not found")
)

// Source describes an upstream XYZ raster tile template.
type Source struct {
	Name        string
	URLTemplate string // Supports {z}, {x}, {y}
	Attribution string
	MaxZoom     int
}

// DefaultSources returns built-in satellite tile sources.
// USGS National Map Imagery is public domain (US coverage, native tiles up to z16).
// Esri World Imagery provides higher native zoom (up to z19) for sharper green/bunker detail.
func DefaultSources() map[string]Source {
	return map[string]Source{
		"usgs": {
			Name:        "usgs",
			URLTemplate: "https://basemap.nationalmap.gov/arcgis/rest/services/USGSImageryOnly/MapServer/tile/{z}/{y}/{x}",
			Attribution: "USGS National Map Imagery",
			MaxZoom:     16,
		},
		"esri": {
			Name:        "esri",
			URLTemplate: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}",
			Attribution: "Esri World Imagery",
			MaxZoom:     19,
		},
	}
}

// Tile holds cached or fetched raster tile bytes.
type Tile struct {
	Data        []byte
	ContentType string
	CacheStatus string // HIT, MISS, or OFFLINE
}

// Proxy serves raster tiles from a local SQLite cache and falls back to upstream when online.
type Proxy struct {
	db      *sql.DB
	sources map[string]Source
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

	return &Proxy{
		db:      db,
		sources: sources,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
		offline: offline,
	}, nil
}

func (p *Proxy) Close() error {
	return p.db.Close()
}

func (p *Proxy) Offline() bool {
	return p.offline
}

// Source looks up a configured tile source by name.
func (p *Proxy) Source(name string) (Source, bool) {
	src, ok := p.sources[name]
	return src, ok
}

// Count returns the total number of cached tiles in SQLite.
func (p *Proxy) Count(ctx context.Context) (int64, error) {
	var n int64
	err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tiles`).Scan(&n)
	return n, err
}

// Get returns a tile from local cache, fetching and caching from upstream if online.
func (p *Proxy) Get(ctx context.Context, sourceName string, z, x, y int) (Tile, error) {
	src, ok := p.sources[sourceName]
	if !ok {
		return Tile{}, ErrUnknownSource
	}
	if !validCoord(z, x, y) {
		return Tile{}, ErrInvalidCoord
	}
	if src.MaxZoom > 0 && z > src.MaxZoom {
		return Tile{CacheStatus: "MISS"}, ErrTileNotFound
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
