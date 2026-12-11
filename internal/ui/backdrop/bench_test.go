package backdrop

import (
	"testing"

	"github.com/lucasb-eyer/go-colorful"
)

func BenchmarkScenes(b *testing.B) {
	for _, s := range Scenes {
		b.Run(s.ID, func(b *testing.B) {
			p, px := s.new(200, 100), make([]colorful.Color, 200*100)
			for i := range b.N {
				p.paint(px, moment{t: float64(i) * 0.31, hour: 12, nudge: longAgo, cheer: longAgo, hand: hand{0.5, 0.5, 0}})
				_ = encode(px, 200, 50, colorful.Color{}, s.Strength)
			}
		})
	}
}
