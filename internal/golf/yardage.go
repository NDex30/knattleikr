package golf

import "math"

// ComputeGreenYardage calculates dynamic Front / Center / Back yardages to a green
// along the player's actual line of approach (pos -> green.Center).
func ComputeGreenYardage(pos Point, green Green) GreenYardage {
	centerM := DistanceMeters(pos, green.Center)
	res := GreenYardage{
		CenterYards: int(math.Round(centerM * MetersToYards)),
		CenterPoint: green.Center,
	}

	if len(green.Polygon) < 3 {
		return res
	}

	pLocal := toLocalMeters(green.Center, pos)
	dist := math.Hypot(pLocal.x, pLocal.y)
	if dist < 0.5 {
		// Standing directly on the center of the green.
		res.FrontYards = 0
		res.BackYards = int(math.Round(maxVertexRadius(green.Center, green.Polygon) * MetersToYards))
		res.HasFrontBack = true
		fp := green.Center
		res.FrontPoint = &fp
		return res
	}

	// Unit vector pointing from player toward green center.
	u := vec2{x: -pLocal.x / dist, y: -pLocal.y / dist}

	// Intersect the approach line L(t) = pLocal + t*u with every polygon edge.
	minT := math.Inf(1)
	maxT := math.Inf(-1)
	hits := 0

	ring := green.Polygon
	n := len(ring)
	for i := 0; i < n; i++ {
		a := toLocalMeters(green.Center, ring[i])
		b := toLocalMeters(green.Center, ring[(i+1)%n])
		if a == b {
			continue
		}
		v := vec2{x: b.x - a.x, y: b.y - a.y}
		denom := cross2(u, v)
		if math.Abs(denom) < 1e-9 {
			continue
		}
		w := vec2{x: a.x - pLocal.x, y: a.y - pLocal.y}
		t := cross2(w, v) / denom
		s := cross2(w, u) / denom
		if s >= -1e-6 && s <= 1+1e-6 {
			if t < minT {
				minT = t
			}
			if t > maxT {
				maxT = t
			}
			hits++
		}
	}

	// Fallback if polygon shape caused fewer than 2 line intersections: project vertices onto u.
	if hits < 2 || maxT-minT < 1.0 {
		minT = math.Inf(1)
		maxT = math.Inf(-1)
		for _, pt := range ring {
			v := toLocalMeters(green.Center, pt)
			proj := dot2(vec2{x: v.x - pLocal.x, y: v.y - pLocal.y}, u)
			if proj < minT {
				minT = proj
			}
			if proj > maxT {
				maxT = proj
			}
		}
	}

	if math.IsInf(minT, 0) || math.IsInf(maxT, 0) {
		return res
	}

	frontT := math.Max(0, minT)
	backT := math.Max(frontT, maxT)

	frontPt := fromLocalMeters(green.Center, vec2{
		x: pLocal.x + frontT*u.x,
		y: pLocal.y + frontT*u.y,
	})
	backPt := fromLocalMeters(green.Center, vec2{
		x: pLocal.x + backT*u.x,
		y: pLocal.y + backT*u.y,
	})

	res.FrontYards = int(math.Round(frontT * MetersToYards))
	res.BackYards = int(math.Round(backT * MetersToYards))
	res.HasFrontBack = true
	res.FrontPoint = &frontPt
	res.BackPoint = &backPt
	return res
}

func maxVertexRadius(origin Point, ring []Point) float64 {
	var maxR float64
	for _, pt := range ring {
		v := toLocalMeters(origin, pt)
		if r := math.Hypot(v.x, v.y); r > maxR {
			maxR = r
		}
	}
	return maxR
}
