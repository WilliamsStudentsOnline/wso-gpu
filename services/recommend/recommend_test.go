package recommend

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func fixture() Catalog {
	return Catalog{Version: 1, Courses: []Course{
		{ID: "A", Title: "Neural Networks", Description: "<p>Neural networks learn representations using gradient optimization.</p>", Listings: []Listing{{Subject: "CSCI", Number: 100}, {Subject: "MATH", Number: 100}}, Terms: []int{1271}},
		{ID: "B", Title: "Learning Representations", Description: "Neural networks, gradient optimization and learning representations.", Listings: []Listing{{Subject: "CSCI", Number: 200}, {Subject: "STAT", Number: 200}}, Terms: []int{1271}},
		{ID: "C", Title: "Ceramics", Description: "Clay sculpture, pottery, kiln firing and ceramic art.", Terms: []int{1273}},
		{ID: "D", Title: "Neural Optimization", Description: "Neural networks and gradient optimization.", Terms: []int{}},
		{ID: "E", Title: "Learning Methods", Description: "Learning networks and gradient representations.", Terms: []int{1271}},
	}}
}
func mustIndex(t *testing.T) *Index {
	t.Helper()
	idx, err := BuildLexical(fixture())
	if err != nil {
		t.Fatal(err)
	}
	return idx
}
func TestCanonicalExclusionsAndTermFilter(t *testing.T) {
	idx := mustIndex(t)
	for _, taken := range [][]Taken{
		{{ID: "A"}, {Codes: []string{"STAT 200"}}},
		{{Title: "Neural Networks", Description: "Neural networks learn representations using gradient optimization."}, {Codes: []string{"CSCI 200"}}},
	} {
		r, err := idx.Recommend(context.Background(), Query{Taken: taken, Term: 1271, Limit: 10}, Embedder{})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Results) != 1 || r.Results[0].Course.ID != "E" {
			t.Fatal("taken/cross-listed/unoffered courses escaped exclusions")
		}
	}
}
func TestWeightsDedupeAndEmptyMatches(t *testing.T) {
	idx := mustIndex(t)
	r, err := idx.Recommend(context.Background(), Query{Taken: []Taken{{ID: "A"}, {Codes: []string{"MATH100"}}}}, Embedder{})
	if err != nil || r.HistoryCount != 1 {
		t.Fatal("cross-listing duplicated profile", err)
	}
	if _, err = idx.Recommend(context.Background(), Query{Taken: []Taken{{ID: "A", Weight: -1}}}, Embedder{}); err == nil {
		t.Fatal("negative weight accepted")
	}
	if _, err = idx.Recommend(context.Background(), Query{Taken: []Taken{{ID: "missing"}}}, Embedder{}); err == nil {
		t.Fatal("unknown identity accepted")
	}
	r, err = idx.Recommend(context.Background(), Query{Taken: []Taken{{Title: "Unrelated", Description: "zzzzzzzz"}}}, Embedder{})
	if err != nil || len(r.Results) != 0 {
		t.Fatal("zero-overlap history should return no recommendations", err)
	}
	// Hand-built unit vectors isolate weighted ranking from language modeling.
	dense := &Index{Provider: "embedding", Model: "fixture", Entries: []Entry{
		{Course: Course{ID: "x", Title: "X"}, Vector: Vector{Dense: []float64{1, 0}}},
		{Course: Course{ID: "y", Title: "Y"}, Vector: Vector{Dense: []float64{0, 1}}},
		{Course: Course{ID: "xx", Title: "XX"}, Vector: Vector{Dense: []float64{1, 0}}},
		{Course: Course{ID: "yy", Title: "YY"}, Vector: Vector{Dense: []float64{0, 1}}},
	}}
	r, err = dense.Recommend(context.Background(), Query{Taken: []Taken{{ID: "x", Weight: 3}, {ID: "y", Weight: 1}}}, Embedder{})
	if err != nil || r.Results[0].Course.ID != "xx" || r.Results[0].Score <= r.Results[1].Score {
		t.Fatal("weights did not affect ranking", err)
	}
}
func TestTitleHTMLAndPersistence(t *testing.T) {
	if Clean("<p>A &amp; B</p><script>tracking()</script><style>bad</style>") != "A & B" {
		t.Fatal("HTML cleanup failed")
	}
	idx := mustIndex(t)
	if Cosine(idx.Lexical(Course{Title: "Neural Networks"}), idx.Entries[0].Vector) <= 0 {
		t.Fatal("title absent from vector")
	}
	hits := idx.Search("MATH 100")
	if len(hits) != 1 || hits[0].ID != "A" {
		t.Fatal("listing search failed")
	}
	hits = idx.Search("Neural Networks")
	if len(hits) == 0 || hits[0].ID != "A" {
		t.Fatal("title search failed")
	}
	path := filepath.Join(t.TempDir(), "index.json")
	if err := Save(path, idx); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := loaded.Recommend(context.Background(), Query{Taken: []Taken{{ID: "A"}}, Limit: 2, Diversity: 0.15}, Embedder{})
	if err != nil || len(r.Results) != 2 {
		t.Fatal("saved index could not rank", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDenseAdapterDocumentsAndResponseIndices(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Input []string `json:"input"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Fatal("bad request")
		}
		if body.Input[0] != "Neural Networks\nNeural networks learn representations using gradient optimization." {
			t.Fatal("title and cleaned description not sent together")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"index":1,"embedding":[0,2]},{"index":0,"embedding":[3,0]}]}`))}, nil
	})}
	cat := fixture()
	cat.Courses = cat.Courses[:2]
	idx, err := BuildDense(context.Background(), cat, Embedder{BaseURL: "http://127.0.0.1:8083/v1", Model: "fake", Client: client}, "synthetic", 2, nil)
	if err != nil || idx.Entries[0].Vector.Dense[0] != 1 || idx.Entries[1].Vector.Dense[1] != 1 {
		t.Fatal("embedding mapping/normalization failed", err)
	}
	if _, err = (Embedder{BaseURL: "https://external.example/v1"}).Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("external embedding endpoint accepted")
	}
}

func TestMetadataRefreshPreservesVectorsAndRejectsTextChanges(t *testing.T) {
	idx := mustIndex(t)
	before, _ := json.Marshal(idx.Entries[0].Vector)
	cat := fixture()
	cat.Courses[0].Divisions = []string{"III"}
	cat.Courses[0].DivisionTerm = 1271
	if err := idx.RefreshMetadata(cat); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(idx.Entries[0].Vector)
	if string(before) != string(after) || len(idx.Entries[0].Course.Divisions) != 1 {
		t.Fatal("metadata refresh changed vectors or lost divisions")
	}
	cat.Courses[0].Title = "Changed title"
	if err := idx.RefreshMetadata(cat); err == nil {
		t.Fatal("text changed without re-embedding")
	}
	if idx.Entries[0].Course.Title == "Changed title" {
		t.Fatal("failed refresh partially changed index")
	}
}
