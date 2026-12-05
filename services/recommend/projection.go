package recommend

import (
	"errors"
	"math"
)

type MapPoint struct {
	ID           string   `json:"crse_id"`
	Title        string   `json:"title"`
	Codes        []string `json:"codes"`
	Subject      string   `json:"subject"`
	Terms        []int    `json:"terms"`
	Divisions    []string `json:"divisions"`
	DivisionTerm int      `json:"division_term"`
	X            float64  `json:"x"`
	Y            float64  `json:"y"`
}
type Projection struct {
	Method     string     `json:"method"`
	Dimensions int        `json:"source_dimensions"`
	Variance   []float64  `json:"variance_explained"`
	Points     []MapPoint `json:"points"`
}

// Project computes two centered principal components by deterministic power
// iteration. This is an overview, not a replacement for full-vector cosine.
func (idx *Index) Project() (Projection, error) {
	dim := len(idx.IDF)
	if idx.Provider == "embedding" {
		dim = len(idx.Entries[0].Vector.Dense)
	}
	out := Projection{Method: "PCA (2D, deterministic power iteration)", Dimensions: dim, Variance: []float64{}, Points: []MapPoint{}}
	if dim < 2 || len(idx.Entries) < 2 {
		return out, errors.New("not enough dimensions/courses to project")
	}
	mean := make([]float64, dim)
	add := func(dst []float64, v Vector, s float64) {
		if len(v.Dense) > 0 {
			for j, x := range v.Dense {
				dst[j] += s * x
			}
		} else {
			for j, x := range v.Sparse {
				dst[j] += s * x
			}
		}
	}
	dot := func(v Vector, a []float64) float64 {
		s := 0.0
		if len(v.Dense) > 0 {
			for j, x := range v.Dense {
				s += x * a[j]
			}
		} else {
			for j, x := range v.Sparse {
				s += x * a[j]
			}
		}
		return s
	}
	for _, e := range idx.Entries {
		add(mean, e.Vector, 1/float64(len(idx.Entries)))
	}
	mdot := func(a []float64) float64 {
		s := 0.0
		for j, x := range mean {
			s += x * a[j]
		}
		return s
	}
	components := [][]float64{}
	for axis := 0; axis < 2; axis++ {
		v := make([]float64, dim)
		for j := range v {
			v[j] = math.Sin(float64(j+1)*12.9898 + float64(axis)*78.233)
		}
		for iteration := 0; iteration < 45; iteration++ {
			next := make([]float64, dim)
			sum := 0.0
			center := mdot(v)
			for _, e := range idx.Entries {
				score := dot(e.Vector, v) - center
				add(next, e.Vector, score)
				sum += score
			}
			for j := range next {
				next[j] -= sum * mean[j]
			}
			for _, previous := range components {
				s := 0.0
				for j, x := range next {
					s += x * previous[j]
				}
				for j := range next {
					next[j] -= s * previous[j]
				}
			}
			norm := 0.0
			for _, x := range next {
				norm += x * x
			}
			norm = math.Sqrt(norm)
			if norm < 1e-12 {
				break
			}
			for j := range next {
				next[j] /= norm
			}
			v = next
		}
		// Orient consistently to avoid arbitrary sign flips across rebuilds.
		max := 0
		for j := range v {
			if math.Abs(v[j]) > math.Abs(v[max]) {
				max = j
			}
		}
		if v[max] < 0 {
			for j := range v {
				v[j] *= -1
			}
		}
		components = append(components, v)
	}
	variance := []float64{0, 0}
	total := 0.0
	for _, e := range idx.Entries {
		x := dot(e.Vector, components[0]) - mdot(components[0])
		y := dot(e.Vector, components[1]) - mdot(components[1])
		variance[0] += x * x
		variance[1] += y * y
		// All index vectors are unit normalized, so E[||x-mean||²] = 1-||mean||².
		subject := ""
		if len(e.Course.Listings) > 0 {
			subject = e.Course.Listings[0].Subject
		}
		out.Points = append(out.Points, MapPoint{ID: e.Course.ID, Title: e.Course.Title, Codes: Codes(e.Course), Subject: subject, Terms: e.Course.Terms, Divisions: e.Course.Divisions, DivisionTerm: e.Course.DivisionTerm, X: x, Y: y})
	}
	for _, x := range mean {
		total += x * x
	}
	total = (1 - total) * float64(len(idx.Entries))
	for _, x := range variance {
		f := 0.0
		if total > 1e-12 {
			f = math.Max(0, math.Min(1, x/total))
		}
		out.Variance = append(out.Variance, f)
	}
	return out, nil
}
