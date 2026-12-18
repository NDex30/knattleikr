package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/NDex30/knattleikr/internal/golf"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("course not found")

// CourseStore persists normalized golf courses in local SQLite.
type CourseStore struct {
	db *sql.DB
}

func Open(dbPath string) (*CourseStore, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create course db dir: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open course db: %w", err)
	}
	db.SetMaxOpenConns(1)

	schema := `
	PRAGMA journal_mode = WAL;
	PRAGMA synchronous = NORMAL;
	CREATE TABLE IF NOT EXISTS courses (
		id         TEXT    PRIMARY KEY,
		name       TEXT    NOT NULL,
		center_lat REAL    NOT NULL,
		center_lon REAL    NOT NULL,
		hole_count INTEGER NOT NULL,
		data_json  TEXT    NOT NULL,
		updated_at INTEGER NOT NULL
	);`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init course schema: %w", err)
	}

	return &CourseStore{db: db}, nil
}

func (s *CourseStore) Close() error {
	return s.db.Close()
}

func (s *CourseStore) SaveCourse(ctx context.Context, c golf.Course) error {
	if c.ID == "" {
		return errors.New("course id is required")
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = time.Now().UTC()
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal course: %w", err)
	}

	_, err = s.db.ExecContext(
		ctx,
		`INSERT OR REPLACE INTO courses (id, name, center_lat, center_lon, hole_count, data_json, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.Center.Lat, c.Center.Lon, len(c.Holes), string(payload), c.UpdatedAt.Unix(),
	)
	if err != nil {
		return fmt.Errorf("save course: %w", err)
	}
	return nil
}

func (s *CourseStore) GetCourse(ctx context.Context, id string) (golf.Course, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT data_json FROM courses WHERE id = ?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return golf.Course{}, ErrNotFound
	}
	if err != nil {
		return golf.Course{}, fmt.Errorf("query course: %w", err)
	}
	var c golf.Course
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return golf.Course{}, fmt.Errorf("unmarshal course: %w", err)
	}
	return c, nil
}

func (s *CourseStore) ListCourses(ctx context.Context) ([]golf.CourseSummary, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, name, center_lat, center_lon, hole_count, updated_at FROM courses ORDER BY updated_at DESC, name ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list courses: %w", err)
	}
	defer rows.Close()

	out := make([]golf.CourseSummary, 0)
	for rows.Next() {
		var cs golf.CourseSummary
		var updated int64
		if err := rows.Scan(&cs.ID, &cs.Name, &cs.Center.Lat, &cs.Center.Lon, &cs.HoleCount, &updated); err != nil {
			return nil, fmt.Errorf("scan course summary: %w", err)
		}
		cs.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, cs)
	}
	return out, rows.Err()
}

func (s *CourseStore) DeleteCourse(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM courses WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
