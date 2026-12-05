package recommend

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTextSearchFiltersAndTitle(t *testing.T) {
	idx := mustIndex(t)
	r, err := idx.SemanticSearch(context.Background(), SearchQuery{Query: "neural gradient optimization", Limit: 2, Term: 1271, ExcludeIDs: []string{"A"}}, Embedder{})
	if err != nil || len(r.Results) != 2 {
		t.Fatal("search failed", err)
	}
	for _, x := range r.Results {
		if x.Course.ID == "A" || x.Course.ID == "C" || x.Course.ID == "D" {
			t.Fatal("exclusion/term filter failed")
		}
	}
	if r.Results[0].Score < r.Results[1].Score {
		t.Fatal("results not ordered")
	}
	if _, err = idx.SemanticSearch(context.Background(), SearchQuery{Query: "  "}, Embedder{}); err == nil {
		t.Fatal("empty query accepted")
	}
	if _, err = idx.SemanticSearch(context.Background(), SearchQuery{Query: "x", Limit: 11}, Embedder{}); err == nil {
		t.Fatal("excess limit accepted")
	}
	if _, err = idx.SemanticSearch(context.Background(), SearchQuery{Query: "x", ExcludeIDs: []string{"bad"}}, Embedder{}); err == nil {
		t.Fatal("unknown exclusion accepted")
	}
}
func TestDenseSearchQueryInstructionAndDimensions(t *testing.T) {
	idx := &Index{Provider: "embedding", Model: "fake", Entries: []Entry{
		{Course: Course{ID: "x", Title: "Relevant"}, Vector: Vector{Dense: []float64{1, 0}}},
		{Course: Course{ID: "y", Title: "Other"}, Vector: Vector{Dense: []float64{0, 1}}},
	}}
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Input []string `json:"input"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Input) != 1 || body.Input[0] != searchInstruction+"make things with clay" {
			t.Fatal("query instruction missing")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"index":0,"embedding":[2,0]}]}`))}, nil
	})}
	r, err := idx.SemanticSearch(context.Background(), SearchQuery{Query: "make things with clay"}, Embedder{BaseURL: "http://127.0.0.1:8083/v1", Model: "fake", Client: client})
	if err != nil || len(r.Results) != 1 || r.Results[0].Course.ID != "x" || r.Results[0].Score != 1 {
		t.Fatal("wrong dense match", err)
	}
}
