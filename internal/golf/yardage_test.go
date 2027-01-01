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

func TestSessionAutoDetectNonSequentialAndGreenProtection(t *testing.T) {
	origin := Point{Lat: 30.2900, Lon: -97.7750}
	// Hole 1 green is only 36m from Hole 2 tee (common tight golf course layout).
	hole1Tee := origin
	hole1Green := fromLocalMeters(origin, vec2{x: 0, y: 320})
	hole2Tee := fromLocalMeters(origin, vec2{x: 36, y: 320})
	hole2Green := fromLocalMeters(origin, vec2{x: 36, y: 20})
	// Hole 10 sits across the course (shotgun start / back-9 start).
	hole10Tee := fromLocalMeters(origin, vec2{x: 400, y: 100})
	hole10Green := fromLocalMeters(origin, vec2{x: 400, y: 450})

	course := Course{
		ID:   "test:smart",
		Name: "Smart Course",
		Holes: []Hole{
			{Number: 1, Par: 4, Tee: hole1Tee, Green: Green{Center: hole1Green}},
			{Number: 2, Par: 4, Tee: hole2Tee, Green: Green{Center: hole2Green}},
			{Number: 10, Par: 4, Tee: hole10Tee, Green: Green{Center: hole10Green}},
		},
	}

	sess := NewSession()
	sess.SetCourse(course, hole1Tee)

	// Putting on Hole 1 green (10m toward Hole 2 tee, so 26m from Hole 2 tee) must NOT flip early.
	puttingPos := fromLocalMeters(hole1Green, vec2{x: 10, y: 0})
	for i := 0; i < 6; i++ {
		if st := sess.Evaluate(puttingPos); st.HoleNumber != 1 {
			t.Fatalf("putting on Hole 1 green prematurely flipped to hole %d", st.HoleNumber)
		}
	}

	// Driving to Hole 10 tee (non-sequential jump) detects Hole 10 after 4 ticks.
	near10Tee := fromLocalMeters(hole10Tee, vec2{x: 18, y: 0}) // forward tee ~18m off OSM point
	for i := 0; i < 3; i++ {
		if st := sess.Evaluate(near10Tee); st.HoleNumber != 1 {
			t.Fatalf("tick %d: prematurely switched to hole %d", i+1, st.HoleNumber)
		}
	}
	if st := sess.Evaluate(near10Tee); st.HoleNumber != 10 {
		t.Fatalf("expected non-sequential auto-detect to Hole 10 on tick 4, got %d", st.HoleNumber)
	}
}

func TestSessionAutoDetectInitialMidRoundLockAndManualResume(t *testing.T) {
	origin := Point{Lat: 30.2900, Lon: -97.7750}
	h1Tee := origin
	h1Green := fromLocalMeters(origin, vec2{x: 0, y: 300})
	h2Tee := fromLocalMeters(origin, vec2{x: 200, y: 0})
	h2Green := fromLocalMeters(origin, vec2{x: 200, y: 300})
	h3Tee := fromLocalMeters(origin, vec2{x: 400, y: 0})
	h3Green := fromLocalMeters(origin, vec2{x: 400, y: 300})

	course := Course{
		ID:   "test:midround",
		Name: "Mid Round Course",
		Holes: []Hole{
			{Number: 1, Par: 4, Tee: h1Tee, Green: Green{Center: h1Green}},
			{Number: 2, Par: 4, Tee: h2Tee, Green: Green{Center: h2Green}},
			{Number: 3, Par: 4, Tee: h3Tee, Green: Green{Center: h3Green}},
		},
	}

	// Boot without GPS, then get first GPS lock in the middle of Hole 2 fairway -> snaps immediately to Hole 2.
	sess := NewSession()
	sess.SetCourse(course, Point{})
	h2MidFairway := fromLocalMeters(origin, vec2{x: 200, y: 150})
	if st := sess.Evaluate(h2MidFairway); st.HoleNumber != 2 {
		t.Fatalf("expected initial GPS lock mid-fairway to snap to Hole 2, got %d", st.HoleNumber)
	}

	// User manually peeks at Hole 1 while standing near Hole 2 tee -> must hold Hole 1 (not yank back immediately).
	sess.Evaluate(h2Tee)
	if _, ok := sess.SelectHole(1); !ok {
		t.Fatal("SelectHole(1) failed")
	}
	for i := 0; i < 6; i++ {
		if st := sess.Evaluate(h2Tee); st.HoleNumber != 1 {
			t.Fatalf("manual hold should prevent immediate yank back to Hole 2, got %d", st.HoleNumber)
		}
	}

	// Once cart drives >50m to Hole 3 tee, manual hold clears and auto-detection picks up Hole 3!
	var st *PlayState
	for i := 0; i < 4; i++ {
		st = sess.Evaluate(h3Tee)
	}
	if st.HoleNumber != 3 {
		t.Fatalf("expected auto-detection to resume and select Hole 3 after driving >50m, got %d", st.HoleNumber)
	}
}

func TestSessionNoGPSFallbackUsesTeeYardage(t *testing.T) {
	origin := Point{Lat: 30.2900, Lon: -97.7750}
	hole1Tee := origin
	hole1Green := fromLocalMeters(origin, vec2{x: 0, y: 320}) // ~350 yd
	hole2Tee := fromLocalMeters(origin, vec2{x: 60, y: 340})
	hole2Green := fromLocalMeters(origin, vec2{x: 60, y: 60})

	course := Course{
		ID:   "test:nogps",
		Name: "Test Course",
		Holes: []Hole{
			{Number: 1, Par: 4, Tee: hole1Tee, Green: Green{Center: hole1Green}},
			{Number: 2, Par: 4, Tee: hole2Tee, Green: Green{Center: hole2Green}},
		},
	}

	sess := NewSession()
	sess.SetCourse(course, Point{})

	// Without GPS (zero Point), yardage must fall back to Hole 1 tee -> green (~350 yd),
	// never ~11.4M yd from (0, 0), and must never auto-advance.
	st := sess.Evaluate(Point{})
	if st == nil {
		t.Fatal("expected non-nil PlayState")
	}
	if st.HoleNumber != 1 {
		t.Fatalf("expected hole 1, got %d", st.HoleNumber)
	}
	expected := int(math.Round(320 * MetersToYards))
	if math.Abs(float64(st.Yardage.CenterYards-expected)) > 1 {
		t.Fatalf("expected tee-to-green yardage ~%d yd without GPS, got %d yd", expected, st.Yardage.CenterYards)
	}
}

func TestOnionCreekLayoutsRoutingAndNumbering(t *testing.T) {
	origin := Point{Lat: 30.136, Lon: -97.786}
	holes := make([]Hole, 27)
	for i := 0; i < 27; i++ {
		holes[i] = Hole{
			Number: i + 1,
			Par:    4,
			Tee:    fromLocalMeters(origin, vec2{x: float64(i * 40), y: 0}),
			Green:  Green{Center: fromLocalMeters(origin, vec2{x: float64(i * 40), y: 300})},
		}
	}

	course := Course{
		ID:    OnionCreekClubOSMID,
		Name:  "Onion Creek Club",
		Holes: holes,
	}

	sess := NewSession()
	sess.SetCourse(course, Point{})

	// Default layout is North 18 (physical 1..18).
	st := sess.Evaluate(holes[0].Tee)
	if st.LayoutID != "north-18" || st.HoleCount != 18 || st.HoleNumber != 1 || st.PhysicalHole != 1 {
		t.Fatalf("unexpected default Onion Creek state: %+v", st)
	}

	// Switch to Original 18 (physical 19..27, 1..4, 14..18).
	h1, ok := sess.SelectLayout("original-18")
	if !ok || h1.Number != 19 {
		t.Fatalf("expected Original 18 Hole 1 to be physical hole 19, got %+v (ok=%v)", h1, ok)
	}
	// Hole 10 of Original 18 must be physical hole 1; Hole 14 must be physical hole 14.
	h10, ok := sess.SelectHole(10)
	if !ok || h10.Number != 1 {
		t.Fatalf("expected Original 18 Hole 10 -> physical 1, got %+v", h10)
	}
	h14, ok := sess.SelectHole(14)
	if !ok || h14.Number != 14 {
		t.Fatalf("expected Original 18 Hole 14 -> physical 14, got %+v", h14)
	}
	st14 := sess.Evaluate(h14.Tee)
	if st14.HoleNumber != 14 || st14.PhysicalHole != 14 || st14.HoleCount != 18 {
		t.Fatalf("unexpected Original 18 Hole 14 state: %+v", st14)
	}

	// Switch to North Back -> Orig Front (physical 10..27).
	nb1, ok := sess.SelectLayout("north-back-orig-front")
	if !ok || nb1.Number != 10 {
		t.Fatalf("expected North Back -> Orig Front Hole 1 -> physical 10, got %+v", nb1)
	}
	nb18, ok := sess.SelectHole(18)
	if !ok || nb18.Number != 27 {
		t.Fatalf("expected North Back -> Orig Front Hole 18 -> physical 27, got %+v", nb18)
	}

	// Switch to Unique 9 (physical 5..13).
	u1, ok := sess.SelectLayout("unique-9")
	if !ok || u1.Number != 5 {
		t.Fatalf("expected Unique 9 Hole 1 -> physical 5, got %+v", u1)
	}
	stU := sess.Evaluate(u1.Tee)
	if stU.HoleCount != 9 || stU.HoleNumber != 1 || stU.PhysicalHole != 5 {
		t.Fatalf("unexpected Unique 9 state: %+v", stU)
	}
}
