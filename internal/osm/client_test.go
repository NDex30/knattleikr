package osm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NDex30/knattleikr/internal/golf"
)

func TestNormalizeOSMElementsFlipsReversedHoleAndMatchesGreen(t *testing.T) {
	bbox := golf.BBox{MinLat: 30.285, MinLon: -97.780, MaxLat: 30.295, MaxLon: -97.770}

	// Hole 2 centerline is intentionally drawn GREEN -> TEE to verify automatic orientation fix.
	elements := []osmElement{
		// Green polygon nodes
		{Type: "node", ID: 1, Lat: 30.2920, Lon: -97.7751},
		{Type: "node", ID: 2, Lat: 30.2920, Lon: -97.7749},
		{Type: "node", ID: 3, Lat: 30.2922, Lon: -97.7749},
		{Type: "node", ID: 4, Lat: 30.2922, Lon: -97.7751},
		// Hole centerline nodes (5 = green end, 6 = tee end)
		{Type: "node", ID: 5, Lat: 30.2921, Lon: -97.7750},
		{Type: "node", ID: 6, Lat: 30.2895, Lon: -97.7750},
		// Bunker nodes
		{Type: "node", ID: 7, Lat: 30.2918, Lon: -97.7752},
		{Type: "node", ID: 8, Lat: 30.2918, Lon: -97.7751},
		{Type: "node", ID: 9, Lat: 30.2919, Lon: -97.7751},
		// Tee box nodes
		{Type: "node", ID: 10, Lat: 30.2894, Lon: -97.7751},
		{Type: "node", ID: 11, Lat: 30.2894, Lon: -97.7749},
		{Type: "node", ID: 12, Lat: 30.2896, Lon: -97.7749},
		{Type: "node", ID: 13, Lat: 30.2896, Lon: -97.7751},

		{Type: "way", ID: 100, Nodes: []int64{1, 2, 3, 4}, Tags: map[string]string{"golf": "green"}},
		{Type: "way", ID: 101, Nodes: []int64{5, 6}, Tags: map[string]string{"golf": "hole", "ref": "2", "par": "4"}},
		{Type: "way", ID: 102, Nodes: []int64{7, 8, 9}, Tags: map[string]string{"golf": "bunker"}},
		{Type: "way", ID: 103, Nodes: []int64{10, 11, 12, 13}, Tags: map[string]string{"golf": "tee"}},
	}

	course := NormalizeOSMElements("way", 42, "Lions Municipal Golf Course", bbox, elements)
	if course.ID != "osm:way:42" || course.Name != "Lions Municipal Golf Course" {
		t.Fatalf("unexpected course header: %+v", course)
	}
	if len(course.Holes) != 1 {
		t.Fatalf("expected 1 hole, got %d", len(course.Holes))
	}
	h := course.Holes[0]
	if h.Number != 2 || h.Par != 4 {
		t.Fatalf("unexpected hole metadata: %+v", h)
	}
	if h.Tee.Lat > 30.290 {
		t.Fatalf("expected hole centerline to flip so Tee is at 30.2895, got %+v", h.Tee)
	}
	if len(h.Green.Polygon) != 4 {
		t.Fatalf("expected matched green polygon (4 vertices), got %d", len(h.Green.Polygon))
	}
	if len(course.Hazards) != 1 || course.Hazards[0].Kind != "bunker" {
		t.Fatalf("expected 1 bunker hazard, got %+v", course.Hazards)
	}
	if len(course.TeeBoxes) != 1 || len(course.TeeBoxes[0].Polygon) != 4 {
		t.Fatalf("expected 1 tee box polygon (4 vertices), got %+v", course.TeeBoxes)
	}
}

func TestClientSearchAndImportViaMockAPIs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/search"):
			_, _ = w.Write([]byte(`[{
				"osm_type":"way","osm_id":77,"lat":"30.29","lon":"-97.775",
				"category":"leisure","type":"golf_course","name":"Mock Golf Club",
				"boundingbox":["30.285","30.295","-97.780","-97.770"]
			}]`))
		case r.URL.Path == "/api/":
			_, _ = w.Write([]byte(`{"features":[{
				"geometry":{"coordinates":[-97.7869,30.1366]},
				"properties":{
					"osm_type":"R","osm_id":12256109,"name":"Onion Creek Club",
					"city":"Austin","state":"Texas",
					"extent":[-97.7944,30.1438,-97.7757,30.1293]
				}
			}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/0.6/map.json"):
			_, _ = w.Write([]byte(`{"elements":[
				{"type":"node","id":1,"lat":30.289,"lon":-97.775},
				{"type":"node","id":2,"lat":30.2905,"lon":-97.775},
				{"type":"way","id":200,"nodes":[1,2],"tags":{"golf":"hole","ref":"1","par":"3"}}
			]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, srv.URL, srv.URL)
	candidates, err := client.SearchNearby(context.Background(), 30.29, -97.775, 5000, "")
	if err != nil {
		t.Fatalf("SearchNearby blank: %v", err)
	}
	if len(candidates) != 1 || candidates[0].Name != "Mock Golf Club" || candidates[0].BBox == nil {
		t.Fatalf("unexpected nearby candidates: %+v", candidates)
	}

	// Non-empty prefix query must route through Photon autocomplete and unpack extent properly.
	typed, err := client.SearchNearby(context.Background(), 30.1366, -97.7869, 5000, "Onion")
	if err != nil {
		t.Fatalf("SearchNearby typed: %v", err)
	}
	if len(typed) != 1 || typed[0].OSMType != "relation" || typed[0].OSMID != 12256109 || typed[0].Location != "Austin, Texas" {
		t.Fatalf("unexpected photon candidates: %+v", typed)
	}
	if typed[0].BBox == nil || typed[0].BBox.MinLat > typed[0].BBox.MaxLat {
		t.Fatalf("invalid unpacked photon bbox: %+v", typed[0].BBox)
	}

	course, err := client.ImportCourse(context.Background(), "way", 77, candidates[0].Name, candidates[0].BBox)
	if err != nil {
		t.Fatalf("ImportCourse: %v", err)
	}
	if len(course.Holes) != 1 || course.Holes[0].Par != 3 {
		t.Fatalf("unexpected imported course: %+v", course)
	}
}

func TestNormalize27HoleCoursePreservesThirdNineOrder(t *testing.T) {
	bbox := golf.BBox{MinLat: 30.12, MinLon: -97.80, MaxLat: 30.15, MaxLon: -97.77}
	elements := []osmElement{
		{Type: "node", ID: 1, Lat: 30.130, Lon: -97.785},
		{Type: "node", ID: 2, Lat: 30.132, Lon: -97.785},
		// First loop (1..2)
		{Type: "way", ID: 100, Nodes: []int64{1, 2}, Tags: map[string]string{"golf": "hole", "ref": "1", "par": "4"}},
		{Type: "way", ID: 101, Nodes: []int64{1, 2}, Tags: map[string]string{"golf": "hole", "ref": "2", "par": "3"}},
		// Second duplicate loop arrives out of order (ref 2 before ref 1)
		{Type: "way", ID: 200, Nodes: []int64{1, 2}, Tags: map[string]string{"golf": "hole", "ref": "2", "par": "5"}},
		{Type: "way", ID: 201, Nodes: []int64{1, 2}, Tags: map[string]string{"golf": "hole", "ref": "1", "par": "4"}},
	}

	c := NormalizeOSMElements("relation", 12256109, "Onion Creek Club", bbox, elements)
	if len(c.Holes) != 4 {
		t.Fatalf("expected 4 holes, got %d", len(c.Holes))
	}
	// Hole 3 must be duplicate ref=1 (par 4), and Hole 4 must be duplicate ref=2 (par 5).
	if c.Holes[2].Number != 3 || c.Holes[2].Par != 4 {
		t.Fatalf("expected Hole 3 to be duplicate ref=1 (par 4), got %+v", c.Holes[2])
	}
	if c.Holes[3].Number != 4 || c.Holes[3].Par != 5 {
		t.Fatalf("expected Hole 4 to be duplicate ref=2 (par 5), got %+v", c.Holes[3])
	}
}
