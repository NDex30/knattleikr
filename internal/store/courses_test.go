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

func TestCourseOverridesMergeShiftPolygonAndReset(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "knattleikr.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	base := golf.Course{
		ID:     "osm:relation:12256109",
		Name:   "Onion Creek Club",
		Center: golf.Point{Lat: 30.136, Lon: -97.786},
		Holes: []golf.Hole{
			{
				Number: 1,
				Par:    4,
				Tee:    golf.Point{Lat: 30.1350, Lon: -97.7860},
				Green: golf.Green{
					Center: golf.Point{Lat: 30.1380, Lon: -97.7860},
					Polygon: []golf.Point{
						{Lat: 30.1379, Lon: -97.7861},
						{Lat: 30.1381, Lon: -97.7859},
						{Lat: 30.1381, Lon: -97.7861},
					},
				},
				Centerline: []golf.Point{
					{Lat: 30.1350, Lon: -97.7860},
					{Lat: 30.1380, Lon: -97.7860},
				},
			},
		},
	}
	if err := s.SaveCourse(ctx, base); err != nil {
		t.Fatalf("SaveCourse: %v", err)
	}

	// Override Tee first, then GreenCenter separately: both must persist together.
	newTee := golf.Point{Lat: 30.1352, Lon: -97.7858}
	if err := s.UpsertOverride(ctx, base.ID, golf.HoleOverride{HoleNumber: 1, Tee: &newTee}); err != nil {
		t.Fatalf("UpsertOverride tee: %v", err)
	}
	newGreen := golf.Point{Lat: 30.1385, Lon: -97.7855} // +0.0005 lat, +0.0005 lon
	if err := s.UpsertOverride(ctx, base.ID, golf.HoleOverride{HoleNumber: 1, GreenCenter: &newGreen}); err != nil {
		t.Fatalf("UpsertOverride green: %v", err)
	}

	merged, err := s.GetCourseWithOverrides(ctx, base.ID)
	if err != nil {
		t.Fatalf("GetCourseWithOverrides: %v", err)
	}
	h := merged.Holes[0]
	if h.Tee != newTee || h.Green.Center != newGreen {
		t.Fatalf("expected merged tee & green overrides, got tee=%+v green=%+v", h.Tee, h.Green.Center)
	}
	// Green polygon vertices must have translated by +0.0005 lat / +0.0005 lon too.
	if h.Green.Polygon[0].Lat < 30.13839 || h.Green.Polygon[0].Lat > 30.13841 {
		t.Fatalf("expected green polygon vertex shifted to ~30.1384, got %.6f", h.Green.Polygon[0].Lat)
	}

	// Deleting override restores original OSM coordinates.
	if err := s.DeleteOverride(ctx, base.ID, 1); err != nil {
		t.Fatalf("DeleteOverride: %v", err)
	}
	restored, err := s.GetCourseWithOverrides(ctx, base.ID)
	if err != nil {
		t.Fatalf("GetCourseWithOverrides restored: %v", err)
	}
	if restored.Holes[0].Tee != base.Holes[0].Tee || restored.Holes[0].Green.Center != base.Holes[0].Green.Center {
		t.Fatalf("expected original OSM coordinates after override reset, got %+v", restored.Holes[0])
	}
}
