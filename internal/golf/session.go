package golf

import "sync"

// Session tracks the active course, active layout routing, active hole, and live yardage state.
type Session struct {
	mu           sync.RWMutex
	course       *Course
	layoutID     string
	layoutName   string
	route        []int // ordered indices into course.Holes
	routeIdx     int   // 0-based index into route
	manualLocked bool
	candidateIdx int
	candidateCnt int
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
	s.manualLocked = false
	s.candidateIdx = -1
	s.candidateCnt = 0

	if len(copied.Holes) == 0 {
		s.layoutID = ""
		s.layoutName = ""
		s.route = nil
		s.routeIdx = 0
		return nil
	}

	if len(copied.Layouts) > 0 {
		s.applyLayoutLocked(copied.Layouts[0])
	} else {
		s.applyDefaultRouteLocked()
	}

	s.routeIdx = 0
	if pos.Lat != 0 || pos.Lon != 0 {
		if idx := nearestRouteIndex(copied.Holes, s.route, pos); idx >= 0 {
			s.routeIdx = idx
		}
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
	s.manualLocked = false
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
			s.manualLocked = false
			s.candidateIdx = -1
			s.candidateCnt = 0
			h := s.course.Holes[s.route[0]]
			return &h, true
		}
	}
	return nil, false
}

// SelectHole switches to the requested 1-based play-order hole number in the active layout.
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
				s.manualLocked = true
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
	s.manualLocked = true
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

// Evaluate computes the current PlayState for a GPS fix and handles gentle hole auto-advance
// along the active layout's hole sequence. When pos is zero (no GPS lock), auto-advance is
// skipped and yardages fall back cleanly to the active hole's tee box.
func (s *Session) Evaluate(pos Point) *PlayState {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.course == nil || len(s.route) == 0 {
		return nil
	}

	hasPos := pos.Lat != 0 || pos.Lon != 0
	if hasPos && !s.manualLocked && s.routeIdx+1 < len(s.route) {
		curr := s.course.Holes[s.route[s.routeIdx]]
		next := s.course.Holes[s.route[s.routeIdx+1]]
		distToNextTee := DistanceMeters(pos, next.Tee)
		distToCurrGreen := DistanceMeters(pos, curr.Green.Center)
		if distToNextTee < 28 && distToCurrGreen > 35 {
			if s.candidateIdx == s.routeIdx+1 {
				s.candidateCnt++
			} else {
				s.candidateIdx = s.routeIdx + 1
				s.candidateCnt = 1
			}
			if s.candidateCnt >= 4 {
				s.routeIdx = s.routeIdx + 1
				s.candidateIdx = -1
				s.candidateCnt = 0
			}
		} else {
			s.candidateIdx = -1
			s.candidateCnt = 0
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

func nearestRouteIndex(holes []Hole, route []int, pos Point) int {
	bestIdx := -1
	bestDist := 1e12
	for rIdx, hIdx := range route {
		h := holes[hIdx]
		d := DistanceMeters(pos, h.Tee)
		if dg := DistanceMeters(pos, h.Green.Center); dg < d {
			d = dg
		}
		if d < bestDist {
			bestDist = d
			bestIdx = rIdx
		}
	}
	return bestIdx
}
