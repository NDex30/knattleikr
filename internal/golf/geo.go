package golf

import "math"

const (
	earthRadiusM  = 6371008.8 // IUGG mean Earth radius in meters
	MetersToYards = 1.0936132983377078
	degToRad      = math.Pi / 180.0
	radToDeg      = 180.0 / math.Pi
)

// DistanceMeters returns the great-circle distance between a and b in meters.
func DistanceMeters(a, b Point) float64 {
	dLat := (b.Lat - a.Lat) * degToRad
	dLon := (b.Lon - a.Lon) * degToRad
	lat1 := a.Lat * degToRad
	lat2 := b.Lat * degToRad

	sinDLat := math.Sin(dLat / 2)
	sinDLon := math.Sin(dLon / 2)
	h := sinDLat*sinDLat + math.Cos(lat1)*math.Cos(lat2)*sinDLon*sinDLon
	if h > 1 {
		h = 1
	}
	return 2 * earthRadiusM * math.Asin(math.Sqrt(h))
}

// DistanceYards returns the great-circle distance between a and b in yards.
func DistanceYards(a, b Point) float64 {
	return DistanceMeters(a, b) * MetersToYards
}

// BearingDeg returns the initial compass bearing [0, 360) from a toward b.
func BearingDeg(a, b Point) float64 {
	p1 := a.Lat * degToRad
	p2 := b.Lat * degToRad
	dLon := (b.Lon - a.Lon) * degToRad

	y := math.Sin(dLon) * math.Cos(p2)
	x := math.Cos(p1)*math.Sin(p2) - math.Sin(p1)*math.Cos(p2)*math.Cos(dLon)
	deg := math.Mod(math.Atan2(y, x)*radToDeg, 360)
	if deg < 0 {
		deg += 360
	}
	return deg
}

// PolygonCentroid computes the area-weighted centroid of a polygon ring,
// falling back to vertex average for degenerate rings.
func PolygonCentroid(ring []Point) Point {
	if len(ring) == 0 {
		return Point{}
	}
	if len(ring) < 3 {
		var sumLat, sumLon float64
		for _, p := range ring {
			sumLat += p.Lat
			sumLon += p.Lon
		}
		n := float64(len(ring))
		return Point{Lat: sumLat / n, Lon: sumLon / n}
	}

	// Compute in local tangent meters around ring[0] for numerical stability.
	origin := ring[0]
	var area2, cx, cy float64
	for i := 0; i < len(ring); i++ {
		p1 := toLocalMeters(origin, ring[i])
		p2 := toLocalMeters(origin, ring[(i+1)%len(ring)])
		cross := p1.x*p2.y - p2.x*p1.y
		area2 += cross
		cx += (p1.x + p2.x) * cross
		cy += (p1.y + p2.y) * cross
	}
	if math.Abs(area2) < 1e-6 {
		var sumLat, sumLon float64
		for _, p := range ring {
			sumLat += p.Lat
			sumLon += p.Lon
		}
		n := float64(len(ring))
		return Point{Lat: sumLat / n, Lon: sumLon / n}
	}
	return fromLocalMeters(origin, vec2{x: cx / (3 * area2), y: cy / (3 * area2)})
}

type vec2 struct {
	x, y float64 // x = East meters, y = North meters
}

func toLocalMeters(origin, p Point) vec2 {
	metersPerDegLat := earthRadiusM * degToRad
	metersPerDegLon := metersPerDegLat * math.Cos(origin.Lat*degToRad)
	return vec2{
		x: (p.Lon - origin.Lon) * metersPerDegLon,
		y: (p.Lat - origin.Lat) * metersPerDegLat,
	}
}

func fromLocalMeters(origin Point, v vec2) Point {
	metersPerDegLat := earthRadiusM * degToRad
	metersPerDegLon := metersPerDegLat * math.Cos(origin.Lat*degToRad)
	return Point{
		Lat: origin.Lat + v.y/metersPerDegLat,
		Lon: origin.Lon + v.x/metersPerDegLon,
	}
}

func cross2(a, b vec2) float64 {
	return a.x*b.y - a.y*b.x
}

func dot2(a, b vec2) float64 {
	return a.x*b.x + a.y*b.y
}
