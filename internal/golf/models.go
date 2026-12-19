package golf

import "time"

// Point represents a WGS84 latitude/longitude coordinate in decimal degrees.
type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// BBox is a geographic bounding box in decimal degrees.
type BBox struct {
	MinLat float64 `json:"minLat"`
	MinLon float64 `json:"minLon"`
	MaxLat float64 `json:"maxLat"`
	MaxLon float64 `json:"maxLon"`
}

// Green holds the green center and optional closed/open boundary ring.
type Green struct {
	Center  Point   `json:"center"`
	Polygon []Point `json:"polygon,omitempty"`
}

// Hole describes a single normalized golf hole.
type Hole struct {
	Number     int     `json:"number"`
	Par        int     `json:"par,omitempty"`
	Handicap   int     `json:"handicap,omitempty"`
	Tee        Point   `json:"tee"`
	Green      Green   `json:"green"`
	Centerline []Point `json:"centerline,omitempty"`
}

// Hazard represents a course bunker or water feature.
type Hazard struct {
	Kind    string  `json:"kind"` // "bunker" or "water"
	Center  Point   `json:"center"`
	Polygon []Point `json:"polygon,omitempty"`
}

// TeeBox represents a mown teeing ground polygon on the course.
type TeeBox struct {
	Center  Point   `json:"center"`
	Polygon []Point `json:"polygon,omitempty"`
}

// Layout defines a playable sequence of physical hole numbers (e.g., 18-hole or 9-hole routing).
type Layout struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Holes []int  `json:"holes"`
}

// Course is the normalized internal representation of a golf course,
// independent of upstream data providers (OSM, manual overrides, etc.).
type Course struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Center    Point     `json:"center"`
	BBox      BBox      `json:"bbox"`
	Holes     []Hole    `json:"holes"`
	Layouts   []Layout  `json:"layouts,omitempty"`
	Hazards   []Hazard  `json:"hazards,omitempty"`
	TeeBoxes  []TeeBox  `json:"teeBoxes,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CourseSummary is lightweight metadata for listing cached courses.
type CourseSummary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Center    Point     `json:"center"`
	HoleCount int       `json:"holeCount"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// GreenYardage holds dynamic approach distances to the active green in yards.
type GreenYardage struct {
	FrontYards   int    `json:"frontYards,omitempty"`
	CenterYards  int    `json:"centerYards"`
	BackYards    int    `json:"backYards,omitempty"`
	HasFrontBack bool   `json:"hasFrontBack"`
	FrontPoint   *Point `json:"frontPoint,omitempty"`
	CenterPoint  Point  `json:"centerPoint"`
	BackPoint    *Point `json:"backPoint,omitempty"`
}

// PlayState is the live golf navigation snapshot streamed to the HUD.
type PlayState struct {
	CourseID          string       `json:"courseId"`
	CourseName        string       `json:"courseName"`
	LayoutID          string       `json:"layoutId,omitempty"`
	LayoutName        string       `json:"layoutName,omitempty"`
	HoleNumber        int          `json:"holeNumber"`   // 1-based play-order hole in active layout
	PhysicalHole      int          `json:"physicalHole"` // underlying physical hole number in Course.Holes
	Par               int          `json:"par,omitempty"`
	HoleCount         int          `json:"holeCount"`
	TeeToGreenBearing float64      `json:"teeToGreenBearing"`
	Yardage           GreenYardage `json:"yardage"`
}
