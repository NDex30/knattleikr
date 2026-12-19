package tiles

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

// MBTilesSource serves raster tiles directly from a local SQLite .mbtiles archive.
// MBTiles stores tiles using the TMS Y-axis convention (origin bottom-left), so XYZ Y is flipped.
type MBTilesSource struct {
	info Source
	db   *sql.DB
}

// OpenMBTiles opens a read-only .mbtiles archive and reads its metadata table.
func OpenMBTiles(sourceName, path string) (*MBTilesSource, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("stat mbtiles %q: %w", path, err)
	}

	dsn := fmt.Sprintf("file:%s?mode=ro", filepath.ToSlash(path))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open mbtiles %q: %w", path, err)
	}
	db.SetMaxOpenConns(1)

	info := Source{
		Name:        sourceName,
		Label:       strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		Attribution: "Local MBTiles",
		MinZoom:     0,
		MaxZoom:     19,
		LocalOnly:   true,
	}

	// Read optional metadata key/value pairs if table exists.
	rows, err := db.Query(`SELECT name, value FROM metadata`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				continue
			}
			v = strings.TrimSpace(v)
			switch strings.ToLower(k) {
			case "name":
				if v != "" {
					info.Label = v
				}
			case "attribution":
				if v != "" {
					info.Attribution = v
				}
			case "minzoom":
				if z, err := strconv.Atoi(v); err == nil && z >= 0 && z <= 22 {
					info.MinZoom = z
				}
			case "maxzoom":
				if z, err := strconv.Atoi(v); err == nil && z >= 0 && z <= 22 {
					info.MaxZoom = z
				}
			}
		}
	}

	// Verify the tiles table is readable.
	var probe int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tiles LIMIT 1`).Scan(&probe); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("invalid mbtiles archive %q (missing tiles table): %w", path, err)
	}

	return &MBTilesSource{
		info: info,
		db:   db,
	}, nil
}

func (m *MBTilesSource) Info() Source {
	return m.info
}

func (m *MBTilesSource) Close() error {
	return m.db.Close()
}

// Get fetches an XYZ tile by converting Y from XYZ (top-left) to TMS (bottom-left).
func (m *MBTilesSource) Get(ctx context.Context, z, x, y int) (Tile, error) {
	if !validCoord(z, x, y) {
		return Tile{}, ErrInvalidCoord
	}
	tmsY := (1 << z) - 1 - y

	var data []byte
	err := m.db.QueryRowContext(
		ctx,
		`SELECT tile_data FROM tiles WHERE zoom_level = ? AND tile_column = ? AND tile_row = ?`,
		z, x, tmsY,
	).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return Tile{CacheStatus: "LOCAL-MISS"}, ErrTileNotFound
	}
	if err != nil {
		return Tile{}, fmt.Errorf("query mbtiles: %w", err)
	}

	return Tile{
		Data:        data,
		ContentType: detectTileContentType(data),
		CacheStatus: "MBTILES",
	}, nil
}

func detectTileContentType(data []byte) string {
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	ct := http.DetectContentType(data)
	if strings.HasPrefix(ct, "image/") {
		return ct
	}
	return "image/jpeg"
}
