package recommend

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

type Taken struct {
	ID          string   `json:"crse_id,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Codes       []string `json:"codes,omitempty"`
	Weight      float64  `json:"weight,omitempty"`
}
type Query struct {
	Taken     []Taken `json:"taken"`
	Limit     int     `json:"limit"`
	Term      int     `json:"term,omitempty"`
	Diversity float64 `json:"diversity,omitempty"`
}
type Match struct {
	ID         string  `json:"crse_id,omitempty"`
	Title      string  `json:"title"`
	Similarity float64 `json:"similarity"`
}
type Recommendation struct {
	Course       Course  `json:"course"`
	Score        float64 `json:"score"`
	RankingScore float64 `json:"ranking_score"`
	Matches      []Match `json:"matches"`
}
type Response struct {
	Provider     string           `json:"provider"`
	Model        string           `json:"model,omitempty"`
	HistoryCount int              `json:"history_count"`
	Candidates   int              `json:"eligible_candidates"`
	Results      []Recommendation `json:"results"`
}

func Codes(c Course) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, l := range c.Listings {
		code := fmt.Sprintf("%s %d%s", l.Subject, l.Number, l.Letter)
		if !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	sort.Strings(out)
	return out
}
func codeKey(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }
func textKey(c Course) string { return fingerprint(strings.ToLower(Document(c))) }
func (idx *Index) Recommend(ctx context.Context, q Query, embed Embedder) (Response, error) {
	out := Response{Provider: idx.Provider, Model: idx.Model, Results: []Recommendation{}}
	if len(q.Taken) == 0 || len(q.Taken) > 200 {
		return out, errors.New("supply 1..200 taken courses")
	}
	if q.Limit == 0 {
		q.Limit = 10
	}
	if q.Limit < 1 || q.Limit > 10 {
		return out, errors.New("limit must be 1..10")
	}
	if math.IsNaN(q.Diversity) || q.Diversity < 0 || q.Diversity > 0.5 {
		return out, errors.New("diversity must be 0..0.5")
	}
	byID := map[string]int{}
	byText := map[string][]int{}
	byTitle := map[string][]int{}
	byCode := map[string][]int{}
	for i, e := range idx.Entries {
		byID[e.Course.ID] = i
		byText[textKey(e.Course)] = append(byText[textKey(e.Course)], i)
		byTitle[strings.ToLower(Clean(e.Course.Title))] = append(byTitle[strings.ToLower(Clean(e.Course.Title))], i)
		for _, c := range Codes(e.Course) {
			byCode[codeKey(c)] = append(byCode[codeKey(c)], i)
		}
	}
	excluded := map[int]bool{}
	seen := map[string]bool{}
	type seed struct {
		course Course
		vector Vector
		weight float64
	}
	seeds := []seed{}
	pending := []int{}
	texts := []string{}
	for _, t := range q.Taken {
		if math.IsNaN(t.Weight) || math.IsInf(t.Weight, 0) || t.Weight < 0 || t.Weight > 100 {
			return out, errors.New("weight must be positive and at most 100")
		}
		if t.Weight == 0 {
			t.Weight = 1
		}
		c := Course{ID: strings.TrimSpace(t.ID), Title: Clean(t.Title), Description: Clean(t.Description)}
		found := -1
		if n, ok := byID[c.ID]; ok {
			found = n
		} else if c.ID != "" {
			return out, errors.New("unknown canonical ID; omit ID for external coursework")
		}
		for _, code := range t.Codes {
			ids := byCode[codeKey(code)]
			if len(ids) > 1 {
				return out, errors.New("ambiguous historical listing code; use canonical ID")
			}
			if len(ids) == 1 {
				if found >= 0 && found != ids[0] {
					return out, errors.New("conflicting course ID and listing code")
				}
				found = ids[0]
			}
		}
		if found < 0 && c.Title != "" {
			ids := byText[textKey(c)]
			if len(ids) > 1 {
				return out, errors.New("ambiguous catalog text; supply canonical ID")
			}
			if len(ids) == 1 {
				found = ids[0]
			}
		}
		if found < 0 && c.Title != "" {
			ids := byTitle[strings.ToLower(c.Title)]
			if len(ids) > 1 {
				return out, errors.New("ambiguous title; supply canonical ID or exact catalog description")
			}
			if len(ids) == 1 {
				found = ids[0]
			}
		}
		key := textKey(c)
		if found >= 0 {
			excluded[found] = true
			key = idx.Entries[found].Course.ID
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		// IDs/codes resolve canonical identity; supplied text still drives similarity.
		if c.Title == "" {
			if found < 0 {
				return out, errors.New("taken course needs a title or resolvable canonical identity")
			}
			c = idx.Entries[found].Course
		}
		if found >= 0 {
			c.ID = idx.Entries[found].Course.ID
		}
		v := Vector{}
		if found >= 0 && textKey(c) == textKey(idx.Entries[found].Course) {
			v = idx.Entries[found].Vector
		} else if idx.Provider == "tfidf" {
			v = idx.Lexical(c)
		} else {
			pending = append(pending, len(seeds))
			texts = append(texts, Document(c))
		}
		seeds = append(seeds, seed{c, v, t.Weight})
	}
	if len(pending) > 0 {
		if embed.Model != "" && embed.Model != idx.Model {
			return out, errors.New("query embedding model differs from index")
		}
		embed.Model = idx.Model
		// Bound each request; course documents use the same symmetric encoding as the index.
		for start := 0; start < len(texts); start += 8 {
			end := start + 8
			if end > len(texts) {
				end = len(texts)
			}
			vs, err := embed.Embed(ctx, texts[start:end])
			if err != nil {
				return out, err
			}
			for j, v := range vs {
				if len(v.Dense) != len(idx.Entries[0].Vector.Dense) {
					return out, errors.New("query/index embedding dimensions differ")
				}
				seeds[pending[start+j]].vector = v
			}
		}
	}
	out.HistoryCount = len(seeds)
	totalW, maxW := 0.0, 0.0
	for _, s := range seeds {
		totalW += s.weight
		maxW = math.Max(maxW, s.weight)
	}
	type candidate struct {
		index  int
		result Recommendation
	}
	candidates := []candidate{}
	for i, e := range idx.Entries {
		if excluded[i] {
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
		best, mean := 0.0, 0.0
		matches := []Match{}
		for _, s := range seeds {
			sim := math.Max(0, Cosine(e.Vector, s.vector))
			best = math.Max(best, sim*s.weight/maxW)
			mean += sim * s.weight / totalW
			if sim > 0 {
				matches = append(matches, Match{s.course.ID, s.course.Title, sim})
			}
		}
		score := 0.7*best + 0.3*mean
		if score <= 0 {
			continue
		}
		sort.SliceStable(matches, func(i, j int) bool { return matches[i].Similarity > matches[j].Similarity })
		if len(matches) > 3 {
			matches = matches[:3]
		}
		candidates = append(candidates, candidate{i, Recommendation{e.Course, score, score, matches}})
	}
	selected := []int{}
	for len(out.Results) < q.Limit && len(candidates) > 0 {
		best := -1
		bestScore := math.Inf(-1)
		for j, c := range candidates {
			redundancy := 0.0
			for _, old := range selected {
				redundancy = math.Max(redundancy, Cosine(idx.Entries[c.index].Vector, idx.Entries[old].Vector))
			}
			rank := (1-q.Diversity)*c.result.Score - q.Diversity*redundancy
			if best < 0 || rank > bestScore || (rank == bestScore && c.result.Course.ID < candidates[best].result.Course.ID) {
				best = j
				bestScore = rank
			}
		}
		chosen := candidates[best]
		chosen.result.RankingScore = bestScore
		out.Results = append(out.Results, chosen.result)
		selected = append(selected, chosen.index)
		candidates = append(candidates[:best], candidates[best+1:]...)
	}
	return out, nil
}

func (idx *Index) Search(query string) []Course {
	q := strings.ToLower(strings.TrimSpace(query))
	words := strings.Fields(q)
	type hit struct {
		c     Course
		score int
	}
	hits := []hit{}
	for _, e := range idx.Entries {
		c := e.Course
		title := strings.ToLower(c.Title)
		codes := strings.ToLower(strings.Join(Codes(c), " "))
		all := title + " " + codes + " " + strings.ToLower(c.Description)
		ok := true
		for _, w := range words {
			if !strings.Contains(all, w) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		score := 0
		if q != "" && strings.Contains(title, q) {
			score += 10
		}
		if q != "" && strings.Contains(codes, q) {
			score += 20
		}
		hits = append(hits, hit{c, score})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].c.Title < hits[j].c.Title
	})
	if len(hits) > 30 {
		hits = hits[:30]
	}
	out := []Course{}
	for _, h := range hits {
		out = append(out, h.c)
	}
	return out
}
