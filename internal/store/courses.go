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
	);
	CREATE TABLE IF NOT EXISTS course_overrides (
		course_id   TEXT    NOT NULL,
		hole_number INTEGER NOT NULL,
		tee_lat     REAL,
		tee_lon     REAL,
		green_lat   REAL,
		green_lon   REAL,
		updated_at  INTEGER NOT NULL,
		PRIMARY KEY (course_id, hole_number)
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
	_, _ = s.db.ExecContext(ctx, `DELETE FROM course_overrides WHERE course_id = ?`, id)
	return nil
}

// GetCourseWithOverrides loads a course and merges all saved manual pin overrides.
func (s *CourseStore) GetCourseWithOverrides(ctx context.Context, id string) (golf.Course, error) {
	c, err := s.GetCourse(ctx, id)
	if err != nil {
		return golf.Course{}, err
	}
	overrides, err := s.ListOverrides(ctx, id)
	if err != nil {
		return golf.Course{}, err
	}
	return golf.ApplyOverrides(c, overrides), nil
}

// ListOverrides returns all saved manual pin overrides for courseID.
func (s *CourseStore) ListOverrides(ctx context.Context, courseID string) ([]golf.HoleOverride, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT hole_number, tee_lat, tee_lon, green_lat, green_lon
		 FROM course_overrides WHERE course_id = ? ORDER BY hole_number ASC`,
		courseID,
	)
	if err != nil {
		return nil, fmt.Errorf("list overrides: %w", err)
	}
	defer rows.Close()

	out := make([]golf.HoleOverride, 0)
	for rows.Next() {
		var holeNum int
		var teeLat, teeLon, greenLat, greenLon sql.NullFloat64
		if err := rows.Scan(&holeNum, &teeLat, &teeLon, &greenLat, &greenLon); err != nil {
			return nil, fmt.Errorf("scan override: %w", err)
		}
		ov := golf.HoleOverride{HoleNumber: holeNum}
		if teeLat.Valid && teeLon.Valid {
			ov.Tee = &golf.Point{Lat: teeLat.Float64, Lon: teeLon.Float64}
		}
		if greenLat.Valid && greenLon.Valid {
			ov.GreenCenter = &golf.Point{Lat: greenLat.Float64, Lon: greenLon.Float64}
		}
		out = append(out, ov)
	}
	return out, rows.Err()
}

// UpsertOverride merges a partial or full hole override (updating Tee preserves GreenCenter and vice versa).
func (s *CourseStore) UpsertOverride(ctx context.Context, courseID string, ov golf.HoleOverride) error {
	if courseID == "" || ov.HoleNumber <= 0 {
		return errors.New("courseID and positive holeNumber are required")
	}

	var curTeeLat, curTeeLon, curGreenLat, curGreenLon sql.NullFloat64
	err := s.db.QueryRowContext(
		ctx,
		`SELECT tee_lat, tee_lon, green_lat, green_lon FROM course_overrides WHERE course_id = ? AND hole_number = ?`,
		courseID, ov.HoleNumber,
	).Scan(&curTeeLat, &curTeeLon, &curGreenLat, &curGreenLon)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("load existing override: %w", err)
	}

	if ov.Tee != nil {
		curTeeLat = sql.NullFloat64{Float64: ov.Tee.Lat, Valid: true}
		curTeeLon = sql.NullFloat64{Float64: ov.Tee.Lon, Valid: true}
	}
	if ov.GreenCenter != nil {
		curGreenLat = sql.NullFloat64{Float64: ov.GreenCenter.Lat, Valid: true}
		curGreenLon = sql.NullFloat64{Float64: ov.GreenCenter.Lon, Valid: true}
	}

	_, err = s.db.ExecContext(
		ctx,
		`INSERT OR REPLACE INTO course_overrides (course_id, hole_number, tee_lat, tee_lon, green_lat, green_lon, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		courseID, ov.HoleNumber, curTeeLat, curTeeLon, curGreenLat, curGreenLon, time.Now().UTC().Unix(),
	)
	if err != nil {
		return fmt.Errorf("save override: %w", err)
	}
	return nil
}

// DeleteOverride removes any manual pin overrides for a single hole, restoring OSM geometry.
func (s *CourseStore) DeleteOverride(ctx context.Context, courseID string, holeNumber int) error {
	_, err := s.db.ExecContext(
		ctx,
		`DELETE FROM course_overrides WHERE course_id = ? AND hole_number = ?`,
		courseID, holeNumber,
	)
	if err != nil {
		return fmt.Errorf("delete override: %w", err)
	}
	return nil
}
