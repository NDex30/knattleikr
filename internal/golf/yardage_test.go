package golf

import (
	"math"
	"testing"
)

func TestDynamicFrontCenterBackRotatesWithApproachAngle(t *testing.T) {
	// Build a rectangular green centered at (30.2900, -97.7750):
	// 40 meters wide East-West (~43.7 yd) x 20 meters deep North-South (~21.9 yd).
	center := Point{Lat: 30.2900, Lon: -97.7750}
	halfW := 20.0 // meters E/W -> total width 40m (~44 yd)
	halfD := 10.0 // meters N/S -> total depth 20m (~22 yd)

	ring := []Point{
		fromLocalMeters(center, vec2{x: -halfW, y: -halfD}),
		fromLocalMeters(center, vec2{x: halfW, y: -halfD}),
		fromLocalMeters(center, vec2{x: halfW, y: halfD}),
		fromLocalMeters(center, vec2{x: -halfW, y: halfD}),
	}
	green := Green{Center: PolygonCentroid(ring), Polygon: ring}

	// Approach from 150m due South: depth along line of play is 20m (~22 yd).
	southPos := fromLocalMeters(center, vec2{x: 0, y: -150})
	southYds := ComputeGreenYardage(southPos, green)
	if !southYds.HasFrontBack {
		t.Fatal("expected HasFrontBack=true for polygon green")
	}
	expectedCenter := int(math.Round(150 * MetersToYards)) // 164 yd
	if math.Abs(float64(southYds.CenterYards-expectedCenter)) > 1 {
		t.Fatalf("south center=%d yd, want ~%d yd", southYds.CenterYards, expectedCenter)
	}
	southDepth := southYds.BackYards - southYds.FrontYards
	if southDepth < 20 || southDepth > 24 {
		t.Fatalf("expected ~22 yd green depth approaching from south, got %d (F=%d M=%d B=%d)",
			southDepth, southYds.FrontYards, southYds.CenterYards, southYds.BackYards)
	}

	// Approach from 150m due West: depth along line of play is now 40m (~44 yd)!
	westPos := fromLocalMeters(center, vec2{x: -150, y: 0})
	westYds := ComputeGreenYardage(westPos, green)
	westDepth := westYds.BackYards - westYds.FrontYards
	if westDepth < 42 || westDepth > 46 {
		t.Fatalf("expected ~44 yd green depth approaching from west, got %d (F=%d M=%d B=%d)",
			westDepth, westYds.FrontYards, westYds.CenterYards, westYds.BackYards)
	}
}

func TestSinglePointGreenFallback(t *testing.T) {
	center := Point{Lat: 30.2900, Lon: -97.7750}
	pos := fromLocalMeters(center, vec2{x: 0, y: -100}) // 100m = 109.36 yd

	yds := ComputeGreenYardage(pos, Green{Center: center})
	if yds.HasFrontBack {
		t.Fatal("expected HasFrontBack=false without polygon")
	}
	if yds.CenterYards != 109 {
		t.Fatalf("expected 109 yd, got %d", yds.CenterYards)
	}
}

func TestSessionAutoAdvanceHysteresis(t *testing.T) {
	origin := Point{Lat: 30.2900, Lon: -97.7750}
	hole1Tee := origin
	hole1Green := fromLocalMeters(origin, vec2{x: 0, y: 320})
	hole2Tee := fromLocalMeters(origin, vec2{x: 60, y: 340})
	hole2Green := fromLocalMeters(origin, vec2{x: 60, y: 60})

	course := Course{
		ID:   "test:1",
		Name: "Test Course",
		Holes: []Hole{
			{Number: 1, Par: 4, Tee: hole1Tee, Green: Green{Center: hole1Green}},
			{Number: 2, Par: 4, Tee: hole2Tee, Green: Green{Center: hole2Green}},
		},
	}

	sess := NewSession()
	sess.SetCourse(course, hole1Tee)

	// 3 ticks near Hole 2 tee should NOT advance yet (prevents noisy false switches).
	for i := 0; i < 3; i++ {
		st := sess.Evaluate(hole2Tee)
		if st.HoleNumber != 1 {
			t.Fatalf("tick %d: prematurely auto-advanced to hole %d", i+1, st.HoleNumber)
		}
	}

	// 4th consecutive tick near Hole 2 tee advances cleanly to Hole 2.
	st := sess.Evaluate(hole2Tee)
	if st.HoleNumber != 2 {
		t.Fatalf("expected auto-advance to hole 2 on tick 4, got hole %d", st.HoleNumber)
	}
}
