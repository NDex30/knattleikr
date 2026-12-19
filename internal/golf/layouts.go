package golf

import "strings"

// OnionCreekClubOSMID is the OpenStreetMap relation ID for Onion Creek Club (Austin, TX).
const OnionCreekClubOSMID = "osm:relation:12256109"

// EnsureLayouts attaches known multi-layout presets to a course when not already populated.
func EnsureLayouts(c Course) Course {
	if len(c.Layouts) > 0 {
		return c
	}
	if presets := DefaultLayoutsForCourse(c); len(presets) > 0 {
		c.Layouts = presets
	}
	return c
}

// DefaultLayoutsForCourse returns verified club layouts for known multi-nine courses.
func DefaultLayoutsForCourse(c Course) []Layout {
	isOnionCreek := c.ID == OnionCreekClubOSMID ||
		strings.Contains(strings.ToLower(c.Name), "onion creek")
	if isOnionCreek && len(c.Holes) == 27 {
		return []Layout{
			{
				ID:    "north-18",
				Name:  "North 18",
				Holes: seqRange(1, 18),
			},
			{
				ID:    "original-18",
				Name:  "Original 18",
				Holes: concatInts(seqRange(19, 27), seqRange(1, 4), seqRange(14, 18)),
			},
			{
				ID:    "north-back-orig-front",
				Name:  "North Back → Orig Front",
				Holes: seqRange(10, 27),
			},
			{
				ID:    "unique-9",
				Name:  "Unique 9",
				Holes: seqRange(5, 13),
			},
			{
				ID:    "all-27",
				Name:  "All 27",
				Holes: seqRange(1, 27),
			},
		}
	}
	return nil
}

func seqRange(start, end int) []int {
	if end < start {
		return nil
	}
	out := make([]int, 0, end-start+1)
	for i := start; i <= end; i++ {
		out = append(out, i)
	}
	return out
}

func concatInts(slices ...[]int) []int {
	var total int
	for _, s := range slices {
		total += len(s)
	}
	out := make([]int, 0, total)
	for _, s := range slices {
		out = append(out, s...)
	}
	return out
}
