package golf

import "sync"

// Session tracks the active course, active hole, and live yardage state.
type Session struct {
	mu           sync.RWMutex
	course       *Course
	holeIndex    int // 0-based index into course.Holes
	manualLocked bool
	candidateIdx int
	candidateCnt int
}

func NewSession() *Session {
	return &Session{candidateIdx: -1}
}

// SetCourse activates a course, choosing the nearest hole to pos (or Hole 1 if pos is zero).
func (s *Session) SetCourse(c Course, pos Point) *Hole {
	s.mu.Lock()
	defer s.mu.Unlock()

	copied := c
	s.course = &copied
	s.holeIndex = 0
	s.manualLocked = false
	s.candidateIdx = -1
	s.candidateCnt = 0

	if len(copied.Holes) == 0 {
		return nil
	}

	if pos.Lat != 0 || pos.Lon != 0 {
		if idx := nearestHoleIndex(copied.Holes, pos); idx >= 0 {
			s.holeIndex = idx
		}
	}
	h := copied.Holes[s.holeIndex]
	return &h
}

func (s *Session) ClearCourse() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.course = nil
	s.holeIndex = 0
	s.manualLocked = false
}

// UpdateCourse replaces the active course geometry in-place while preserving the current hole.
func (s *Session) UpdateCourse(c Course) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.course == nil || s.course.ID != c.ID {
		return
	}
	currHoleNum := 0
	if s.holeIndex >= 0 && s.holeIndex < len(s.course.Holes) {
		currHoleNum = s.course.Holes[s.holeIndex].Number
	}
	copied := c
	s.course = &copied
	s.holeIndex = 0
	for i := range copied.Holes {
		if copied.Holes[i].Number == currHoleNum {
			s.holeIndex = i
			break
		}
	}
}

// SelectHole switches to the requested 1-based hole number.
func (s *Session) SelectHole(holeNum int) (*Hole, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.course == nil {
		return nil, false
	}
	for i := range s.course.Holes {
		if s.course.Holes[i].Number == holeNum {
			s.holeIndex = i
			s.manualLocked = true
			s.candidateIdx = -1
			s.candidateCnt = 0
			h := s.course.Holes[i]
			return &h, true
		}
	}
	return nil, false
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

// Evaluate computes the current PlayState for a GPS fix and handles gentle hole auto-advance.
func (s *Session) Evaluate(pos Point) *PlayState {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.course == nil || len(s.course.Holes) == 0 {
		return nil
	}

	// Auto-advance only to the immediate next hole when standing close to its tee box
	// for 4 consecutive ticks and clearly away from the current green.
	if !s.manualLocked && s.holeIndex+1 < len(s.course.Holes) {
		curr := s.course.Holes[s.holeIndex]
		next := s.course.Holes[s.holeIndex+1]
		distToNextTee := DistanceMeters(pos, next.Tee)
		distToCurrGreen := DistanceMeters(pos, curr.Green.Center)
		if distToNextTee < 28 && distToCurrGreen > 35 {
			if s.candidateIdx == s.holeIndex+1 {
				s.candidateCnt++
			} else {
				s.candidateIdx = s.holeIndex + 1
				s.candidateCnt = 1
			}
			if s.candidateCnt >= 4 {
				s.holeIndex = s.holeIndex + 1
				s.candidateIdx = -1
				s.candidateCnt = 0
			}
		} else {
			s.candidateIdx = -1
			s.candidateCnt = 0
		}
	}

	hole := s.course.Holes[s.holeIndex]
	bearing := BearingDeg(hole.Tee, hole.Green.Center)
	yardage := ComputeGreenYardage(pos, hole.Green)

	return &PlayState{
		CourseID:          s.course.ID,
		CourseName:        s.course.Name,
		HoleNumber:        hole.Number,
		Par:               hole.Par,
		HoleCount:         len(s.course.Holes),
		TeeToGreenBearing: bearing,
		Yardage:           yardage,
	}
}

func nearestHoleIndex(holes []Hole, pos Point) int {
	bestIdx := -1
	bestDist := 1e12
	for i, h := range holes {
		d := DistanceMeters(pos, h.Tee)
		if dg := DistanceMeters(pos, h.Green.Center); dg < d {
			d = dg
		}
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	return bestIdx
}
