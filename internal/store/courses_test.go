package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/NDex30/knattleikr/internal/golf"
)

func TestCourseStoreCRUD(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "knattleikr.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	course := golf.Course{
		ID:     "osm:way:999",
		Name:   "Austin Municipal",
		Center: golf.Point{Lat: 30.29, Lon: -97.775},
		Holes: []golf.Hole{
			{
				Number: 1,
				Par:    4,
				Tee:    golf.Point{Lat: 30.289, Lon: -97.775},
				Green:  golf.Green{Center: golf.Point{Lat: 30.292, Lon: -97.775}},
			},
		},
	}

	if err := s.SaveCourse(ctx, course); err != nil {
		t.Fatalf("SaveCourse: %v", err)
	}

	got, err := s.GetCourse(ctx, course.ID)
	if err != nil {
		t.Fatalf("GetCourse: %v", err)
	}
	if got.Name != course.Name || len(got.Holes) != 1 || got.Holes[0].Par != 4 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	list, err := s.ListCourses(ctx)
	if err != nil || len(list) != 1 || list[0].HoleCount != 1 {
		t.Fatalf("ListCourses unexpected: %+v (err=%v)", list, err)
	}

	if err := s.DeleteCourse(ctx, course.ID); err != nil {
		t.Fatalf("DeleteCourse: %v", err)
	}
	if _, err := s.GetCourse(ctx, course.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
