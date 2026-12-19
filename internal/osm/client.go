package osm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NDex30/knattleikr/internal/golf"
)

const (
	DefaultNominatimURL = "https://nominatim.openstreetmap.org"
	DefaultPhotonURL    = "https://photon.komoot.io"
	DefaultOSMAPIURL    = "https://api.openstreetmap.org"
)

// Candidate represents a golf course discovered via OpenStreetMap (Photon / Nominatim).
type Candidate struct {
	ID        string     `json:"id"` // e.g. "osm:way:12345"
	OSMType   string     `json:"osmType"`
	OSMID     int64      `json:"osmId"`
	Name      string     `json:"name"`
	Location  string     `json:"location,omitempty"`
	Center    golf.Point `json:"center"`
	BBox      *golf.BBox `json:"bbox,omitempty"`
	DistanceM float64    `json:"distanceM"`
}

// Client discovers golf courses via Photon (typeahead) & Nominatim (nearby bbox),
// and imports full geometry via OSM API v0.6.
type Client struct {
	nominatimURL string
	photonURL    string
	osmAPIURL    string
	http         *http.Client
}

func NewClient(nominatimURL, photonURL, osmAPIURL string) *Client {
	if nominatimURL == "" {
		nominatimURL = DefaultNominatimURL
	}
	if photonURL == "" {
		photonURL = DefaultPhotonURL
	}
	if osmAPIURL == "" {
		osmAPIURL = DefaultOSMAPIURL
	}
	return &Client{
		nominatimURL: strings.TrimRight(nominatimURL, "/"),
		photonURL:    strings.TrimRight(photonURL, "/"),
		osmAPIURL:    strings.TrimRight(osmAPIURL, "/"),
		http: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

type nominatimResult struct {
	OSMType     string   `json:"osm_type"`
	OSMID       int64    `json:"osm_id"`
	Lat         string   `json:"lat"`
	Lon         string   `json:"lon"`
	Category    string   `json:"category"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	BoundingBox []string `json:"boundingbox"` // [minLat, maxLat, minLon, maxLon]
}

type photonResponse struct {
	Features []photonFeature `json:"features"`
}

type photonFeature struct {
	Geometry struct {
		Coordinates []float64 `json:"coordinates"` // [lon, lat]
	} `json:"geometry"`
	Properties struct {
		OSMType string    `json:"osm_type"` // "W", "R", "N"
		OSMID   int64     `json:"osm_id"`
		Name    string    `json:"name"`
		City    string    `json:"city"`
		State   string    `json:"state"`
		Country string    `json:"country"`
		Extent  []float64 `json:"extent"` // [minLon, maxLat, maxLon, minLat]
	} `json:"properties"`
}

// SearchNearby discovers golf courses near (lat, lon).
// When query is non-empty, uses Photon's fast prefix autocomplete filtered to leisure=golf_course.
// When query is blank, uses Nominatim bounded to the surrounding radius.
func (c *Client) SearchNearby(ctx context.Context, lat, lon float64, radiusM int, query string) ([]Candidate, error) {
	if q := strings.TrimSpace(query); q != "" {
		return c.searchPhoton(ctx, lat, lon, q)
	}
	return c.searchNominatimNearby(ctx, lat, lon, radiusM)
}

func (c *Client) searchPhoton(ctx context.Context, lat, lon float64, query string) ([]Candidate, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("osm_tag", "leisure:golf_course")
	params.Set("lat", fmt.Sprintf("%.5f", lat))
	params.Set("lon", fmt.Sprintf("%.5f", lon))
	params.Set("limit", "20")

	endpoint := c.photonURL + "/api/?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "knattleikr/0.3 (personal golf GPS dashboard)")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("photon request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("photon status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var parsed photonResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode photon response: %w", err)
	}

	origin := golf.Point{Lat: lat, Lon: lon}
	seen := make(map[string]bool)
	results := make([]Candidate, 0, len(parsed.Features))

	for _, f := range parsed.Features {
		var osmType string
		switch strings.ToUpper(f.Properties.OSMType) {
		case "W":
			osmType = "way"
		case "R":
			osmType = "relation"
		default:
			continue
		}
		if f.Properties.OSMID <= 0 || len(f.Geometry.Coordinates) < 2 {
			continue
		}
		id := fmt.Sprintf("osm:%s:%d", osmType, f.Properties.OSMID)
		if seen[id] {
			continue
		}
		seen[id] = true

		name := strings.TrimSpace(f.Properties.Name)
		if name == "" {
			continue
		}
		center := golf.Point{
			Lat: f.Geometry.Coordinates[1],
			Lon: f.Geometry.Coordinates[0],
		}

		var bbox *golf.BBox
		if len(f.Properties.Extent) == 4 {
			e := f.Properties.Extent
			bbox = &golf.BBox{
				MinLon: math.Min(e[0], e[2]),
				MaxLon: math.Max(e[0], e[2]),
				MinLat: math.Min(e[1], e[3]),
				MaxLat: math.Max(e[1], e[3]),
			}
		}

		locParts := make([]string, 0, 2)
		if f.Properties.City != "" {
			locParts = append(locParts, f.Properties.City)
		}
		if f.Properties.State != "" {
			locParts = append(locParts, f.Properties.State)
		}

		results = append(results, Candidate{
			ID:        id,
			OSMType:   osmType,
			OSMID:     f.Properties.OSMID,
			Name:      name,
			Location:  strings.Join(locParts, ", "),
			Center:    center,
			BBox:      bbox,
			DistanceM: golf.DistanceMeters(origin, center),
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].DistanceM < results[j].DistanceM
	})
	return results, nil
}

func (c *Client) searchNominatimNearby(ctx context.Context, lat, lon float64, radiusM int) ([]Candidate, error) {
	if radiusM <= 0 {
		radiusM = 20000
	}
	if radiusM > 80000 {
		radiusM = 80000
	}

	dLat := float64(radiusM) / 111320.0
	cosLat := math.Cos(lat * math.Pi / 180.0)
	if cosLat < 0.1 {
		cosLat = 0.1
	}
	dLon := float64(radiusM) / (111320.0 * cosLat)

	// Nominatim viewbox format: left(minLon),top(maxLat),right(maxLon),bottom(minLat)
	viewbox := fmt.Sprintf("%.5f,%.5f,%.5f,%.5f", lon-dLon, lat+dLat, lon+dLon, lat-dLat)

	params := url.Values{}
	params.Set("format", "jsonv2")
	params.Set("limit", "25")
	params.Set("viewbox", viewbox)
	params.Set("q", "golf course")
	params.Set("bounded", "1")

	endpoint := c.nominatimURL + "/search?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "knattleikr/0.2 (personal golf GPS dashboard)")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nominatim request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("nominatim status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var raw []nominatimResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode nominatim response: %w", err)
	}

	origin := golf.Point{Lat: lat, Lon: lon}
	seen := make(map[string]bool)
	results := make([]Candidate, 0, len(raw))

	for _, item := range raw {
		if item.OSMType != "way" && item.OSMType != "relation" {
			continue
		}
		// Keep golf courses only (filters out clubhouses/buildings with the same name).
		if item.Type != "golf_course" {
			continue
		}
		id := fmt.Sprintf("osm:%s:%d", item.OSMType, item.OSMID)
		if seen[id] {
			continue
		}
		seen[id] = true

		cLat, err1 := strconv.ParseFloat(item.Lat, 64)
		cLon, err2 := strconv.ParseFloat(item.Lon, 64)
		if err1 != nil || err2 != nil {
			continue
		}

		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = strings.Split(item.DisplayName, ",")[0]
		}

		var bbox *golf.BBox
		if len(item.BoundingBox) == 4 {
			minLat, e1 := strconv.ParseFloat(item.BoundingBox[0], 64)
			maxLat, e2 := strconv.ParseFloat(item.BoundingBox[1], 64)
			minLon, e3 := strconv.ParseFloat(item.BoundingBox[2], 64)
			maxLon, e4 := strconv.ParseFloat(item.BoundingBox[3], 64)
			if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
				bbox = &golf.BBox{
					MinLat: minLat,
					MinLon: minLon,
					MaxLat: maxLat,
					MaxLon: maxLon,
				}
			}
		}

		center := golf.Point{Lat: cLat, Lon: cLon}
		results = append(results, Candidate{
			ID:        id,
			OSMType:   item.OSMType,
			OSMID:     item.OSMID,
			Name:      name,
			Center:    center,
			BBox:      bbox,
			DistanceM: golf.DistanceMeters(origin, center),
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].DistanceM < results[j].DistanceM
	})
	return results, nil
}

type osmMapResponse struct {
	Elements []osmElement `json:"elements"`
}

type osmElement struct {
	Type    string            `json:"type"` // "node", "way", "relation"
	ID      int64             `json:"id"`
	Lat     float64           `json:"lat"`
	Lon     float64           `json:"lon"`
	Nodes   []int64           `json:"nodes"`
	Members []osmRelMember    `json:"members"`
	Tags    map[string]string `json:"tags"`
}

type osmRelMember struct {
	Type string `json:"type"`
	Ref  int64  `json:"ref"`
	Role string `json:"role"`
}

// ImportCourse fetches all golf features inside the course bounding box via OSM API v0.6
// and normalizes them into Knattleikr's golf.Course model.
// If hintBBox is nil, the course's full geometry is fetched first to derive its bounding box.
func (c *Client) ImportCourse(ctx context.Context, osmType string, osmID int64, hintName string, hintBBox *golf.BBox) (golf.Course, error) {
	if osmType != "way" && osmType != "relation" {
		return golf.Course{}, fmt.Errorf("unsupported osmType %q (want way or relation)", osmType)
	}
	if osmID <= 0 {
		return golf.Course{}, errors.New("osmID must be positive")
	}

	var bbox golf.BBox
	name := strings.TrimSpace(hintName)

	if hintBBox != nil && hintBBox.MaxLat > hintBBox.MinLat && hintBBox.MaxLon > hintBBox.MinLon {
		bbox = *hintBBox
	} else {
		// Fetch the course object's own geometry to compute its bounding box and name.
		fullURL := fmt.Sprintf("%s/api/0.6/%s/%d/full.json", c.osmAPIURL, osmType, osmID)
		fullResp, err := c.fetchOSMJSON(ctx, fullURL)
		if err != nil {
			return golf.Course{}, fmt.Errorf("fetch course bounds: %w", err)
		}
		derivedBBox, derivedName, ok := boundsFromElements(fullResp.Elements, osmType, osmID)
		if !ok {
			return golf.Course{}, fmt.Errorf("could not determine bounds for %s/%d", osmType, osmID)
		}
		bbox = derivedBBox
		if name == "" {
			name = derivedName
		}
	}

	// Expand bounds slightly (~60m) so edge tees/greens right on the boundary are captured,
	// while keeping the bbox safely under OSM API v0.6's 0.25 sq deg limit.
	const padDeg = 0.0006
	minLat := bbox.MinLat - padDeg
	minLon := bbox.MinLon - padDeg
	maxLat := bbox.MaxLat + padDeg
	maxLon := bbox.MaxLon + padDeg

	mapURL := fmt.Sprintf("%s/api/0.6/map.json?bbox=%.6f,%.6f,%.6f,%.6f",
		c.osmAPIURL, minLon, minLat, maxLon, maxLat)
	mapResp, err := c.fetchOSMJSON(ctx, mapURL)
	if err != nil {
		return golf.Course{}, fmt.Errorf("fetch course map: %w", err)
	}

	return NormalizeOSMElements(osmType, osmID, name, bbox, mapResp.Elements), nil
}

func (c *Client) fetchOSMJSON(ctx context.Context, endpoint string) (osmMapResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return osmMapResponse{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "knattleikr/0.2 (personal golf GPS dashboard)")

	resp, err := c.http.Do(req)
	if err != nil {
		return osmMapResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return osmMapResponse{}, fmt.Errorf("osm api status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var parsed osmMapResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&parsed); err != nil {
		return osmMapResponse{}, fmt.Errorf("decode osm json: %w", err)
	}
	return parsed, nil
}

func boundsFromElements(elements []osmElement, osmType string, osmID int64) (golf.BBox, string, bool) {
	bbox := golf.BBox{
		MinLat: math.Inf(1),
		MinLon: math.Inf(1),
		MaxLat: math.Inf(-1),
		MaxLon: math.Inf(-1),
	}
	var name string
	foundNodes := false

	for _, el := range elements {
		if el.Type == "node" {
			foundNodes = true
			if el.Lat < bbox.MinLat {
				bbox.MinLat = el.Lat
			}
			if el.Lat > bbox.MaxLat {
				bbox.MaxLat = el.Lat
			}
			if el.Lon < bbox.MinLon {
				bbox.MinLon = el.Lon
			}
			if el.Lon > bbox.MaxLon {
				bbox.MaxLon = el.Lon
			}
		}
		if el.Type == osmType && el.ID == osmID && el.Tags != nil {
			if n := strings.TrimSpace(el.Tags["name"]); n != "" {
				name = n
			}
		}
	}
	return bbox, name, foundNodes
}

// NormalizeOSMElements converts raw OSM v0.6 nodes/ways/relations into a clean golf.Course.
func NormalizeOSMElements(osmType string, osmID int64, name string, bbox golf.BBox, elements []osmElement) golf.Course {
	nodes := make(map[int64]golf.Point, len(elements)/2)
	ways := make(map[int64][]int64)

	for _, el := range elements {
		switch el.Type {
		case "node":
			nodes[el.ID] = golf.Point{Lat: el.Lat, Lon: el.Lon}
		case "way":
			ways[el.ID] = el.Nodes
			if name == "" && el.Type == osmType && el.ID == osmID {
				name = strings.TrimSpace(el.Tags["name"])
			}
		case "relation":
			if name == "" && el.Type == osmType && el.ID == osmID {
				name = strings.TrimSpace(el.Tags["name"])
			}
		}
	}

	if name == "" {
		name = fmt.Sprintf("Golf Course (%s %d)", osmType, osmID)
	}

	center := golf.Point{
		Lat: (bbox.MinLat + bbox.MaxLat) / 2,
		Lon: (bbox.MinLon + bbox.MaxLon) / 2,
	}

	resolveWay := func(nodeIDs []int64) []golf.Point {
		pts := make([]golf.Point, 0, len(nodeIDs))
		for _, id := range nodeIDs {
			if pt, ok := nodes[id]; ok {
				pts = append(pts, pt)
			}
		}
		return pts
	}

	extractPoints := func(el osmElement) []golf.Point {
		switch el.Type {
		case "node":
			return []golf.Point{{Lat: el.Lat, Lon: el.Lon}}
		case "way":
			return resolveWay(el.Nodes)
		case "relation":
			for _, m := range el.Members {
				if m.Type == "way" && (m.Role == "outer" || m.Role == "") {
					if nodeIDs, ok := ways[m.Ref]; ok {
						pts := resolveWay(nodeIDs)
						if len(pts) > 0 {
							return pts
						}
					}
				}
			}
		}
		return nil
	}

	var greens []golf.Green
	var pins []golf.Point
	var tees []golf.Point
	var teeBoxes []golf.TeeBox
	var hazards []golf.Hazard
	type rawHole struct {
		osmID    int64
		num      int
		par      int
		handicap int
		line     []golf.Point
	}
	var rawHoles []rawHole

	for _, el := range elements {
		if el.Tags == nil {
			continue
		}
		kind := el.Tags["golf"]
		if kind == "" {
			continue
		}
		pts := extractPoints(el)
		if len(pts) == 0 {
			continue
		}

		// Only keep features inside the expanded course bbox (avoids grabbing adjacent courses).
		refPt := pts[0]
		if len(pts) >= 3 {
			refPt = golf.PolygonCentroid(pts)
		}
		if !inBBox(refPt, bbox, 0.001) {
			continue
		}

		switch kind {
		case "green":
			if len(pts) >= 3 {
				greens = append(greens, golf.Green{
					Center:  golf.PolygonCentroid(pts),
					Polygon: pts,
				})
			} else {
				greens = append(greens, golf.Green{Center: pts[0]})
			}
		case "pin":
			pins = append(pins, pts[0])
		case "tee":
			if len(pts) >= 3 {
				centerPt := golf.PolygonCentroid(pts)
				tees = append(tees, centerPt)
				teeBoxes = append(teeBoxes, golf.TeeBox{
					Center:  centerPt,
					Polygon: pts,
				})
			} else {
				tees = append(tees, pts[0])
			}
		case "bunker":
			if len(pts) >= 3 {
				hazards = append(hazards, golf.Hazard{
					Kind:    "bunker",
					Center:  golf.PolygonCentroid(pts),
					Polygon: pts,
				})
			}
		case "water_hazard", "lateral_water_hazard":
			if len(pts) >= 3 {
				hazards = append(hazards, golf.Hazard{
					Kind:    "water",
					Center:  golf.PolygonCentroid(pts),
					Polygon: pts,
				})
			}
		case "hole":
			if len(pts) < 2 {
				continue
			}
			rawHoles = append(rawHoles, rawHole{
				osmID:    el.ID,
				num:      parsePositiveInt(el.Tags["ref"]),
				par:      parsePositiveInt(el.Tags["par"]),
				handicap: parsePositiveInt(el.Tags["handicap"]),
				line:     pts,
			})
		}
	}

	// Sort raw holes by OSM ID first so earlier-mapped nines claim 1..18 consistently,
	// and duplicate loops (e.g. a 27-hole course's third 1..9) stay grouped cleanly.
	sort.Slice(rawHoles, func(i, j int) bool {
		return rawHoles[i].osmID < rawHoles[j].osmID
	})

	// Build normalized holes, orienting every centerline tee -> green and attaching green polygons.
	type pendingHole struct {
		origRef int
		hole    golf.Hole
	}
	holes := make([]golf.Hole, 0, len(rawHoles))
	var duplicates []pendingHole
	usedNum := make(map[int]bool)

	for _, rh := range rawHoles {
		line := append([]golf.Point(nil), rh.line...)
		startPt := line[0]
		endPt := line[len(line)-1]

		startGreen, startGreenDist := nearestGreen(startPt, greens)
		endGreen, endGreenDist := nearestGreen(endPt, greens)

		if startGreen != nil && startGreenDist < 55 && (endGreen == nil || startGreenDist < endGreenDist) {
			reversePoints(line)
			startPt = line[0]
			endPt = line[len(line)-1]
			endGreen = startGreen
			endGreenDist = startGreenDist
		} else if startGreen == nil && endGreen == nil {
			_, startTeeDist := nearestPoint(startPt, tees)
			_, endTeeDist := nearestPoint(endPt, tees)
			if endTeeDist < 40 && endTeeDist < startTeeDist {
				reversePoints(line)
				startPt = line[0]
				endPt = line[len(line)-1]
			}
		}

		green := golf.Green{Center: endPt}
		if endGreen != nil && endGreenDist <= 65 {
			green = *endGreen
		} else if pinPt, pinDist := nearestPoint(endPt, pins); pinDist <= 30 {
			green = golf.Green{Center: pinPt}
		}

		h := golf.Hole{
			Number:     rh.num,
			Par:        rh.par,
			Handicap:   rh.handicap,
			Tee:        startPt,
			Green:      green,
			Centerline: line,
		}
		if rh.num <= 0 || usedNum[rh.num] {
			h.Number = 0
			duplicates = append(duplicates, pendingHole{origRef: rh.num, hole: h})
		} else {
			usedNum[rh.num] = true
			holes = append(holes, h)
		}
	}

	// Preserve playing order of duplicate/additional nines (e.g. second ref 1..9 -> holes 19..27).
	sort.SliceStable(duplicates, func(i, j int) bool {
		a, b := duplicates[i].origRef, duplicates[j].origRef
		if a == 0 {
			return false
		}
		if b == 0 {
			return true
		}
		return a < b
	})

	nextNum := 1
	for _, dup := range duplicates {
		for usedNum[nextNum] {
			nextNum++
		}
		dup.hole.Number = nextNum
		usedNum[nextNum] = true
		holes = append(holes, dup.hole)
	}

	sort.Slice(holes, func(i, j int) bool {
		return holes[i].Number < holes[j].Number
	})

	// Fallback if OSM had greens tagged but no golf=hole ways.
	if len(holes) == 0 && len(greens) > 0 {
		for i, g := range greens {
			holes = append(holes, golf.Hole{
				Number: i + 1,
				Tee:    center,
				Green:  g,
			})
		}
	}

	return golf.Course{
		ID:        fmt.Sprintf("osm:%s:%d", osmType, osmID),
		Name:      name,
		Center:    center,
		BBox:      bbox,
		Holes:     holes,
		Hazards:   hazards,
		TeeBoxes:  teeBoxes,
		UpdatedAt: time.Now().UTC(),
	}
}

func inBBox(p golf.Point, b golf.BBox, pad float64) bool {
	return p.Lat >= b.MinLat-pad && p.Lat <= b.MaxLat+pad &&
		p.Lon >= b.MinLon-pad && p.Lon <= b.MaxLon+pad
}

func nearestGreen(p golf.Point, greens []golf.Green) (*golf.Green, float64) {
	if len(greens) == 0 {
		return nil, 1e12
	}
	bestIdx := -1
	bestDist := 1e12
	for i := range greens {
		d := golf.DistanceMeters(p, greens[i].Center)
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return nil, 1e12
	}
	return &greens[bestIdx], bestDist
}

func nearestPoint(p golf.Point, pts []golf.Point) (golf.Point, float64) {
	if len(pts) == 0 {
		return golf.Point{}, 1e12
	}
	best := pts[0]
	bestDist := golf.DistanceMeters(p, best)
	for _, q := range pts[1:] {
		if d := golf.DistanceMeters(p, q); d < bestDist {
			bestDist = d
			best = q
		}
	}
	return best, bestDist
}

func reversePoints(pts []golf.Point) {
	for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
		pts[i], pts[j] = pts[j], pts[i]
	}
}

func parsePositiveInt(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	end := 0
	for end < len(raw) && raw[end] >= '0' && raw[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, err := strconv.Atoi(raw[:end])
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
