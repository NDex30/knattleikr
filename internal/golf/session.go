package golf

import "sync"

const (
	// Auto-hole detection tuning constants (meters).
	autoDetectTeeRadiusM       = 45.0  // catches forward/mid/back tees around OSM tee point
	autoDetectMinCurrGreenM    = 30.0  // never switch while putting on or chipping right around current green
	autoDetectGreenMarginM     = 12.0  // candidate tee must be meaningfully closer than current green
	autoDetectCurrTeeMarginM   = 8.0   // candidate tee must be meaningfully closer than current tee
	autoDetectNextHoleBonusM   = 15.0  // prefer routeIdx+1 when adjacent tees are nearby
	autoDetectInitialMaxDistM  = 250.0 // initial mid-round lock on first GPS fix after boot
	autoDetectManualHoldClearM = 50.0  // resume auto-detection once cart drives >50m from manual pick
	autoDetectConfirmTicks     = 4
)

// Session tracks the active course, active layout routing, active hole, and live yardage state.
type Session struct {
	mu               sync.RWMutex
	course           *Course
	layoutID         string
	layoutName       string
	route            []int // ordered indices into course.Holes
	routeIdx         int   // 0-based index into route
	needsInitialLock bool
	lastPos          Point
	manualHold       bool
	manualHoldOrigin Point
	candidateIdx     int
	candidateCnt     int
}

func NewSession() *Session {
	return &Session{candidateIdx: -1}
}

// SetCourse activates a course (attaching default presets if any), choosing the nearest hole
// in the default layout to pos (or play-order Hole 1 if pos is zero).
func (s *Session) SetCourse(c Course, pos Point) *Hole {
	s.mu.Lock()
	defer s.mu.Unlock()

	copied := EnsureLayouts(c)
	s.course = &copied
	s.manualHold = false
	s.manualHoldOrigin = Point{}
	s.candidateIdx = -1
	s.candidateCnt = 0

	if len(copied.Holes) == 0 {
		s.layoutID = ""
		s.layoutName = ""
		s.route = nil
		s.routeIdx = 0
		s.needsInitialLock = false
		return nil
	}

	if len(copied.Layouts) > 0 {
		s.applyLayoutLocked(copied.Layouts[0])
	} else {
		s.applyDefaultRouteLocked()
	}

	s.routeIdx = 0
	if pos.Lat != 0 || pos.Lon != 0 {
		s.lastPos = pos
		s.needsInitialLock = false
		if idx, dist := nearestRouteIndexWithDist(copied.Holes, s.route, pos); idx >= 0 && dist <= autoDetectInitialMaxDistM {
			s.routeIdx = idx
		}
	} else {
		s.needsInitialLock = true
	}
	h := copied.Holes[s.route[s.routeIdx]]
	return &h
}

func (s *Session) ClearCourse() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.course = nil
	s.layoutID = ""
	s.layoutName = ""
	s.route = nil
	s.routeIdx = 0
	s.needsInitialLock = false
	s.manualHold = false
	s.manualHoldOrigin = Point{}
	s.candidateIdx = -1
	s.candidateCnt = 0
}

// UpdateCourse replaces the active course geometry in-place while preserving layout & current hole.
func (s *Session) UpdateCourse(c Course) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.course == nil || s.course.ID != c.ID {
		return
	}
	prevRouteIdx := s.routeIdx
	prevLayoutID := s.layoutID

	copied := EnsureLayouts(c)
	s.course = &copied

	matched := false
	if prevLayoutID != "" {
		for _, l := range copied.Layouts {
			if l.ID == prevLayoutID {
				s.applyLayoutLocked(l)
				matched = true
				break
			}
		}
	}
	if !matched {
		if len(copied.Layouts) > 0 {
			s.applyLayoutLocked(copied.Layouts[0])
		} else {
			s.applyDefaultRouteLocked()
		}
	}

	if prevRouteIdx >= 0 && prevRouteIdx < len(s.route) {
		s.routeIdx = prevRouteIdx
	} else {
		s.routeIdx = 0
	}
}

// SelectLayout switches the active routing (e.g. "original-18", "north-18", "unique-9")
// and resets to play-order Hole 1 of that layout.
func (s *Session) SelectLayout(layoutID string) (*Hole, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.course == nil {
		return nil, false
	}
	for _, l := range s.course.Layouts {
		if l.ID == layoutID {
			s.applyLayoutLocked(l)
			if len(s.route) == 0 {
				return nil, false
			}
			s.routeIdx = 0
			s.needsInitialLock = false
			s.manualHold = false
			s.manualHoldOrigin = Point{}
			s.candidateIdx = -1
			s.candidateCnt = 0
			h := s.course.Holes[s.route[0]]
			return &h, true
		}
	}
	return nil, false
}

// SelectHole switches to the requested 1-based play-order hole number in the active layout.
// Manual selection pauses auto-hole detection until the cart drives away from the current spot.
func (s *Session) SelectHole(playHoleNum int) (*Hole, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.course == nil || len(s.route) == 0 {
		return nil, false
	}
	// If no named layout is active, match by physical hole Number first for backwards compatibility.
	if s.layoutID == "" {
		for idx, hIdx := range s.route {
			if s.course.Holes[hIdx].Number == playHoleNum {
				s.routeIdx = idx
				s.needsInitialLock = false
				s.manualHold = true
				s.manualHoldOrigin = s.lastPos
				s.candidateIdx = -1
				s.candidateCnt = 0
				h := s.course.Holes[hIdx]
				return &h, true
			}
		}
		return nil, false
	}

	if playHoleNum < 1 || playHoleNum > len(s.route) {
		return nil, false
	}
	s.routeIdx = playHoleNum - 1
	s.needsInitialLock = false
	s.manualHold = true
	s.manualHoldOrigin = s.lastPos
	s.candidateIdx = -1
	s.candidateCnt = 0
	h := s.course.Holes[s.route[s.routeIdx]]
	return &h, true
}

// ActiveCourse returns a copy of the currently active course, or nil if none is selected.
func (s *Session) ActiveCourse() *Course {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.course == nil {
		return nil
	}
	copied := *s.course
	return &copied
}

// Evaluate computes the current PlayState for a GPS fix and handles smart hole auto-detection
// across the active layout's routing (sequential advance, non-sequential/shotgun starts, and
// initial mid-round lock on first GPS fix). When pos is zero (no GPS lock), auto-detection is
// skipped and yardages fall back cleanly to the active hole's tee box.
func (s *Session) Evaluate(pos Point) *PlayState {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.course == nil || len(s.route) == 0 {
		return nil
	}

	hasPos := pos.Lat != 0 || pos.Lon != 0
	if hasPos {
		s.lastPos = pos

		if s.manualHold {
			if s.manualHoldOrigin.Lat == 0 && s.manualHoldOrigin.Lon == 0 {
				s.manualHoldOrigin = pos
			} else if DistanceMeters(pos, s.manualHoldOrigin) > autoDetectManualHoldClearM {
				s.manualHold = false
				s.manualHoldOrigin = Point{}
			}
		}

		if !s.manualHold && s.needsInitialLock {
			s.needsInitialLock = false
			if idx, dist := nearestRouteIndexWithDist(s.course.Holes, s.route, pos); idx >= 0 && dist <= autoDetectInitialMaxDistM {
				s.routeIdx = idx
				s.candidateIdx = -1
				s.candidateCnt = 0
			}
		} else if !s.manualHold {
			bestCand := s.detectTeeCandidateLocked(pos)
			if bestCand >= 0 {
				if s.candidateIdx == bestCand {
					s.candidateCnt++
				} else {
					s.candidateIdx = bestCand
					s.candidateCnt = 1
				}
				if s.candidateCnt >= autoDetectConfirmTicks {
					s.routeIdx = bestCand
					s.candidateIdx = -1
					s.candidateCnt = 0
				}
			} else {
				s.candidateIdx = -1
				s.candidateCnt = 0
			}
		}
	}

	hole := s.course.Holes[s.route[s.routeIdx]]
	bearing := BearingDeg(hole.Tee, hole.Green.Center)
	origin := pos
	if !hasPos {
		origin = hole.Tee
	}
	yardage := ComputeGreenYardage(origin, hole.Green)

	displayHoleNum := hole.Number
	if s.layoutID != "" {
		displayHoleNum = s.routeIdx + 1
	}

	return &PlayState{
		CourseID:          s.course.ID,
		CourseName:        s.course.Name,
		LayoutID:          s.layoutID,
		LayoutName:        s.layoutName,
		HoleNumber:        displayHoleNum,
		PhysicalHole:      hole.Number,
		Par:               hole.Par,
		HoleCount:         len(s.route),
		TeeToGreenBearing: bearing,
		Yardage:           yardage,
	}
}

func (s *Session) detectTeeCandidateLocked(pos Point) int {
	curr := s.course.Holes[s.route[s.routeIdx]]
	distToCurrGreen := DistanceMeters(pos, curr.Green.Center)
	if distToCurrGreen <= autoDetectMinCurrGreenM {
		return -1
	}
	distToCurrTee := DistanceMeters(pos, curr.Tee)

	bestIdx := -1
	bestScore := 1e12
	for rIdx, hIdx := range s.route {
		if rIdx == s.routeIdx {
			continue
		}
		cand := s.course.Holes[hIdx]
		dTee := DistanceMeters(pos, cand.Tee)
		if dTee >= autoDetectTeeRadiusM {
			continue
		}
		if dTee+autoDetectGreenMarginM >= distToCurrGreen {
			continue
		}
		if dTee+autoDetectCurrTeeMarginM >= distToCurrTee {
			continue
		}
		score := dTee
		if rIdx == s.routeIdx+1 {
			score -= autoDetectNextHoleBonusM
		}
		if score < bestScore {
			bestScore = score
			bestIdx = rIdx
		}
	}
	return bestIdx
}

func (s *Session) applyDefaultRouteLocked() {
	s.layoutID = ""
	s.layoutName = ""
	s.route = make([]int, len(s.course.Holes))
	for i := range s.course.Holes {
		s.route[i] = i
	}
}

func (s *Session) applyLayoutLocked(l Layout) {
	byNum := make(map[int]int, len(s.course.Holes))
	for i, h := range s.course.Holes {
		byNum[h.Number] = i
	}
	route := make([]int, 0, len(l.Holes))
	for _, num := range l.Holes {
		if idx, ok := byNum[num]; ok {
			route = append(route, idx)
		}
	}
	if len(route) == 0 {
		s.applyDefaultRouteLocked()
		return
	}
	s.layoutID = l.ID
	s.layoutName = l.Name
	s.route = route
}

func nearestRouteIndexWithDist(holes []Hole, route []int, pos Point) (int, float64) {
	bestIdx := -1
	bestDist := 1e12
	for rIdx, hIdx := range route {
		h := holes[hIdx]
		d := DistanceMeters(pos, h.Tee)
		if dg := DistanceMeters(pos, h.Green.Center); dg < d {
			d = dg
		}
		// Also check midpoint between tee and green so booting mid-fairway locks accurately.
		mid := Point{
			Lat: (h.Tee.Lat + h.Green.Center.Lat) / 2,
			Lon: (h.Tee.Lon + h.Green.Center.Lon) / 2,
		}
		if dm := DistanceMeters(pos, mid); dm < d {
			d = dm
		}
		if d < bestDist {
			bestDist = d
			bestIdx = rIdx
		}
	}
	return bestIdx, bestDist
}
