package golf

// HoleOverride stores user-adjusted tee or green pin coordinates for a single hole,
// kept separate from raw OSM imports so refreshes never lose manual tweaks.
type HoleOverride struct {
	HoleNumber  int    `json:"holeNumber"`
	Tee         *Point `json:"tee,omitempty"`
	GreenCenter *Point `json:"greenCenter,omitempty"`
}

// ApplyOverrides returns a deep-copied Course with all matching hole overrides applied.
func ApplyOverrides(c Course, overrides []HoleOverride) Course {
	if len(overrides) == 0 || len(c.Holes) == 0 {
		return c
	}

	byHole := make(map[int]HoleOverride, len(overrides))
	for _, ov := range overrides {
		byHole[ov.HoleNumber] = ov
	}

	out := c
	out.Holes = make([]Hole, len(c.Holes))
	for i, h := range c.Holes {
		copied := h
		if len(h.Centerline) > 0 {
			copied.Centerline = append([]Point(nil), h.Centerline...)
		}
		if len(h.Green.Polygon) > 0 {
			copied.Green.Polygon = append([]Point(nil), h.Green.Polygon...)
		}

		if ov, ok := byHole[h.Number]; ok {
			if ov.Tee != nil {
				copied.Tee = *ov.Tee
				if len(copied.Centerline) > 0 {
					copied.Centerline[0] = *ov.Tee
				}
			}
			if ov.GreenCenter != nil {
				dLat := ov.GreenCenter.Lat - copied.Green.Center.Lat
				dLon := ov.GreenCenter.Lon - copied.Green.Center.Lon
				copied.Green.Center = *ov.GreenCenter
				for j := range copied.Green.Polygon {
					copied.Green.Polygon[j].Lat += dLat
					copied.Green.Polygon[j].Lon += dLon
				}
				if len(copied.Centerline) > 0 {
					copied.Centerline[len(copied.Centerline)-1] = *ov.GreenCenter
				}
			}
		}

		out.Holes[i] = copied
	}
	return out
}
