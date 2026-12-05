// Package recommend implements catalog-only vector retrieval. No user histories
// or review text are stored in the index.
package recommend

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type Listing struct {
	Subject        string `json:"subject"`
	Number         int    `json:"number"`
	Letter         string `json:"letter"`
	FirstValidYear int    `json:"first_valid_year"`
	LastValidYear  int    `json:"last_valid_year"`
}
type Course struct {
	ID           string    `json:"crse_id"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	Listings     []Listing `json:"listings"`
	Terms        []int     `json:"terms"`
	Divisions    []string  `json:"divisions,omitempty"`
	DivisionTerm int       `json:"division_term,omitempty"`
}
type Catalog struct {
	Version int      `json:"schema_version"`
	Courses []Course `json:"courses"`
}
type Vector struct {
	Sparse map[int]float64 `json:"sparse,omitempty"`
	Dense  []float64       `json:"dense,omitempty"`
}
type Entry struct {
	Course Course `json:"course"`
	Vector Vector `json:"vector"`
}
type Index struct {
	Version     int            `json:"schema_version"`
	Provider    string         `json:"provider"`
	Model       string         `json:"model,omitempty"`
	Revision    string         `json:"revision,omitempty"`
	CatalogHash string         `json:"catalog_hash"`
	Vocabulary  map[string]int `json:"vocabulary,omitempty"`
	IDF         []float64      `json:"idf,omitempty"`
	Entries     []Entry        `json:"entries"`
}

var tags = regexp.MustCompile(`(?is)</?[a-z][^>]*>`)
var activeHTML = regexp.MustCompile(`(?is)<(?:script|style)\b[^>]*>.*?</(?:script|style)\s*>`)

func Clean(s string) string {
	s = activeHTML.ReplaceAllString(s, " ")
	s = tags.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}
func Document(c Course) string    { return Clean(c.Title) + "\n" + Clean(c.Description) }
func fingerprint(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func ReadCatalog(path string) (Catalog, error) {
	var c Catalog
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if c.Version != 1 || len(c.Courses) == 0 {
		return c, errors.New("unsupported or empty catalog")
	}
	seen := map[string]bool{}
	for i := range c.Courses {
		x := &c.Courses[i]
		x.ID = strings.TrimSpace(x.ID)
		x.Title = Clean(x.Title)
		x.Description = Clean(x.Description)
		if x.ID == "" || x.Title == "" || seen[x.ID] {
			return c, errors.New("missing or duplicate canonical course ID/title")
		}
		seen[x.ID] = true
		sort.Ints(x.Terms)
	}
	sort.Slice(c.Courses, func(i, j int) bool { return c.Courses[i].ID < c.Courses[j].ID })
	return c, nil
}

var stop = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Fields("a an and are as at be been being by can could course courses for from has have how in into is it its may of on or our that the their them these they this those through to was we were what when where which who will with would you your students student study studies introduction introductory also including include includes topics topic") {
		m[s] = true
	}
	return m
}()

func tokens(s string) []string {
	words := strings.FieldsFunc(strings.ToLower(Clean(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := []string{}
	for _, w := range words {
		if len(w) > 1 && !stop[w] {
			out = append(out, w)
		}
	}
	return out
}
func features(c Course) map[string]float64 {
	f := map[string]float64{}
	for _, w := range tokens(c.Description) {
		f[w]++
	}
	for _, w := range tokens(c.Title) {
		f[w] += 3
	} // Explicit title boost in the lexical baseline.
	return f
}
func (idx *Index) Lexical(c Course) Vector {
	v := Vector{Sparse: map[int]float64{}}
	for word, n := range features(c) {
		if id, ok := idx.Vocabulary[word]; ok {
			v.Sparse[id] = (1 + math.Log(n)) * idx.IDF[id]
		}
	}
	Normalize(&v)
	return v
}
func BuildLexical(cat Catalog) (*Index, error) {
	b, _ := json.Marshal(cat)
	idx := &Index{Version: 1, Provider: "tfidf", CatalogHash: fingerprint(string(b)), Vocabulary: map[string]int{}}
	df := map[string]int{}
	for _, c := range cat.Courses {
		for w := range features(c) {
			df[w]++
		}
	}
	words := []string{}
	for w := range df {
		words = append(words, w)
	}
	sort.Strings(words)
	if len(words) == 0 {
		return nil, errors.New("catalog has no searchable text")
	}
	for i, w := range words {
		idx.Vocabulary[w] = i
		idx.IDF = append(idx.IDF, math.Log((1+float64(len(cat.Courses)))/(1+float64(df[w])))+1)
	}
	for _, c := range cat.Courses {
		idx.Entries = append(idx.Entries, Entry{c, idx.Lexical(c)})
	}
	return idx, nil
}
func Normalize(v *Vector) bool {
	n := 0.0
	for _, x := range v.Dense {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
		n += x * x
	}
	for _, x := range v.Sparse {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
		n += x * x
	}
	if n == 0 {
		return false
	}
	n = math.Sqrt(n)
	for i := range v.Dense {
		v.Dense[i] /= n
	}
	for i := range v.Sparse {
		v.Sparse[i] /= n
	}
	return true
}
func Cosine(a, b Vector) float64 {
	n := 0.0
	if len(a.Dense) > 0 {
		for i, x := range a.Dense {
			if i < len(b.Dense) {
				n += x * b.Dense[i]
			}
		}
	} else {
		if len(a.Sparse) > len(b.Sparse) {
			a, b = b, a
		}
		for k, x := range a.Sparse {
			n += x * b.Sparse[k]
		}
	}
	return math.Max(-1, math.Min(1, n))
}
func Save(path string, idx *Index) error {
	b, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	// The caller creates the parent directory. Atomic replace avoids partial indexes.
	f, err := os.CreateTemp(dir(path), ".index-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// RefreshMetadata preserves embeddings and refuses changes to any indexed text.
func (idx *Index) RefreshMetadata(cat Catalog) error {
	if len(cat.Courses) != len(idx.Entries) {
		return errors.New("catalog identities changed; rebuild index")
	}
	fresh := map[string]Course{}
	for _, c := range cat.Courses {
		fresh[c.ID] = c
	}
	for _, e := range idx.Entries {
		c, ok := fresh[e.Course.ID]
		if !ok || Document(c) != Document(e.Course) {
			return errors.New("catalog identity/text changed; rebuild index")
		}
	}
	for i := range idx.Entries {
		idx.Entries[i].Course = fresh[idx.Entries[i].Course.ID]
	}
	b, _ := json.Marshal(cat)
	idx.CatalogHash = fingerprint(string(b))
	return nil
}
func Load(path string) (*Index, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var idx Index
	if err = json.Unmarshal(b, &idx); err != nil {
		return nil, err
	}
	if idx.Version != 1 || (idx.Provider != "tfidf" && idx.Provider != "embedding") || len(idx.Entries) == 0 {
		return nil, errors.New("invalid index metadata")
	}
	seen := map[string]bool{}
	dim := 0
	for i := range idx.Entries {
		e := &idx.Entries[i]
		if e.Course.ID == "" || seen[e.Course.ID] {
			return nil, errors.New("invalid canonical identities")
		}
		seen[e.Course.ID] = true
		if idx.Provider == "embedding" {
			if dim == 0 {
				dim = len(e.Vector.Dense)
			}
			if dim == 0 || len(e.Vector.Dense) != dim || len(e.Vector.Sparse) > 0 {
				return nil, errors.New("inconsistent embedding dimensions")
			}
		} else {
			for k := range e.Vector.Sparse {
				if k < 0 || k >= len(idx.IDF) {
					return nil, errors.New("invalid lexical dimensions")
				}
			}
		}
		if !Normalize(&e.Vector) {
			return nil, errors.New("invalid index vector")
		}
	}
	return &idx, nil
}
