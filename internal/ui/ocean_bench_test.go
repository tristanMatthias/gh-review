package ui

import "testing"

func BenchmarkOcean(b *testing.B) {
	r := castRays(200, 100)
	for i := range b.N {
		_ = r.render(200, 50, float64(i)*0.05, 12, 0.3)
	}
}
