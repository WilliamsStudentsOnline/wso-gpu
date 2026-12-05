package recommend

import (
	"math"
	"testing"
)

func TestProjectionCentersAndExplainsVariance(t *testing.T) {
	idx := &Index{Provider: "embedding", Entries: []Entry{
		{Course: Course{ID: "a"}, Vector: Vector{Dense: []float64{1, 0, 0}}},
		{Course: Course{ID: "b"}, Vector: Vector{Dense: []float64{-1, 0, 0}}},
		{Course: Course{ID: "c"}, Vector: Vector{Dense: []float64{0, 1, 0}}},
		{Course: Course{ID: "d"}, Vector: Vector{Dense: []float64{0, -1, 0}}},
	}}
	p, err := idx.Project()
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Points) != 4 || p.Dimensions != 3 || math.Abs(p.Variance[0]+p.Variance[1]-1) > 1e-6 {
		t.Fatal("projection variance incorrect")
	}
	x, y := 0.0, 0.0
	for _, v := range p.Points {
		if math.IsNaN(v.X) || math.IsNaN(v.Y) {
			t.Fatal("nonfinite projection")
		}
		x += v.X
		y += v.Y
	}
	if math.Abs(x) > 1e-6 || math.Abs(y) > 1e-6 {
		t.Fatal("projection not centered")
	}
}
