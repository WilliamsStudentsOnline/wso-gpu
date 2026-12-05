package recommend

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

type SearchQuery struct {
	Query      string   `json:"query"`
	Limit      int      `json:"limit"`
	Term       int      `json:"term,omitempty"`
	ExcludeIDs []string `json:"exclude_crse_ids,omitempty"`
}
type SearchResult struct {
	Course Course  `json:"course"`
	Score  float64 `json:"score"`
}
type SearchResponse struct {
	Provider   string         `json:"provider"`
	Model      string         `json:"model,omitempty"`
	Candidates int            `json:"eligible_candidates"`
	Results    []SearchResult `json:"results"`
}

// Course history uses symmetric document embeddings. Free-text retrieval instead
// uses the embedding model's query-side instruction format; corpus vectors stay
// unchanged. Never generate catalog rows or SQL from the user's text.
const searchInstruction = "Instruct: Given a student's interests or desired course experience, retrieve university courses whose titles and descriptions best match.\nQuery: "

func (idx *Index) SemanticSearch(ctx context.Context, q SearchQuery, embed Embedder) (SearchResponse, error) {
	out := SearchResponse{Provider: idx.Provider, Model: idx.Model, Results: []SearchResult{}}
	q.Query = strings.TrimSpace(q.Query)
	if q.Query == "" || utf8.RuneCountInString(q.Query) > 8000 {
		return out, errors.New("query must contain 1..8000 characters")
	}
	if q.Limit == 0 {
		q.Limit = 10
	}
	if q.Limit < 1 || q.Limit > 10 {
		return out, errors.New("limit must be 1..10")
	}
	if len(q.ExcludeIDs) > 200 {
		return out, errors.New("at most 200 excluded canonical IDs")
	}
	excluded := map[string]bool{}
	known := map[string]bool{}
	for _, e := range idx.Entries {
		known[e.Course.ID] = true
	}
	for _, id := range q.ExcludeIDs {
		if !known[id] {
			return out, errors.New("unknown excluded canonical ID")
		}
		excluded[id] = true
	}
	var v Vector
	if idx.Provider == "tfidf" {
		v = idx.Lexical(Course{Description: q.Query})
	} else {
		if embed.Model != "" && embed.Model != idx.Model {
			return out, errors.New("query embedding model differs from index")
		}
		embed.Model = idx.Model
		vectors, err := embed.Embed(ctx, []string{searchInstruction + q.Query})
		if err != nil {
			return out, err
		}
		v = vectors[0]
		if len(v.Dense) != len(idx.Entries[0].Vector.Dense) {
			return out, errors.New("query/index embedding dimensions differ")
		}
	}
	for _, e := range idx.Entries {
		if excluded[e.Course.ID] {
			continue
		}
		if q.Term != 0 {
			ok := false
			for _, t := range e.Course.Terms {
				if t == q.Term {
					ok = true
					break
				}
			}
			if !ok {
				continue
			}
		}
		out.Candidates++
		score := math.Max(0, Cosine(e.Vector, v))
		if score > 0 {
			out.Results = append(out.Results, SearchResult{e.Course, score})
		}
	}
	sort.Slice(out.Results, func(i, j int) bool {
		a, b := out.Results[i], out.Results[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.Course.ID < b.Course.ID
	})
	if len(out.Results) > q.Limit {
		out.Results = out.Results[:q.Limit]
	}
	return out, nil
}
