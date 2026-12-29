package mission

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

func TestDistances(t *testing.T) {
	const n = 23
	rng := rand.New(rand.NewPCG(1, 2))
	target := make([]bool, n*n)
	for range 9 {
		target[rng.IntN(n*n)] = true
	}
	got := distances(n, func(i int) bool { return target[i] })
	for i := range got {
		want := math.Inf(1)
		for j := range target {
			if target[j] {
				want = min(want, math.Hypot(float64(i%n-j%n), float64(i/n-j/n)))
			}
		}
		if math.Abs(float64(got[i])-want) > 1e-3 {
			t.Fatalf("sample %v: %v, want %v", i, got[i], want)
		}
	}
}

func TestCurve(t *testing.T) {
	v := []float32{0, 15}
	for _, c := range [][2]float32{{0, 0}, {curveStep / 2, 7.5}, {curveStep, 15}, {200, 15}} {
		if got := curve(v, c[0]); got != c[1] {
			t.Errorf("at %v m: %v, want %v", c[0], got, c[1])
		}
	}
	if curve(nil, 5) != 0 {
		t.Error("a zone without a curve is not flat")
	}
}

func TestRamp(t *testing.T) {
	for _, c := range [][4]float32{{0, 2.5, 0, 1}, {2.5, 2.5, 0, 0}, {5, 2.5, 0, 0}, {0.2, 0.1, 0.3, 0.5}, {1, 1, 1, 1}} {
		if got := ramp(c[0], c[1], c[2]); max(got-c[3], c[3]-got) > 1e-6 {
			t.Errorf("ramp(%v, %v, %v) = %v, want %v", c[0], c[1], c[2], got, c[3])
		}
	}
}

func TestNoiseRepeats(t *testing.T) {
	n := &noise{size: 4, pix: make([]uint8, 4*4*4)}
	for i := range n.pix {
		n.pix[i] = uint8(i * 37)
	}
	p := mgl32.Vec2{13, -77}
	if a, b := n.at(p, 100, 1), n.at(p.Add(mgl32.Vec2{100, -200}), 100, 1); max(a-b, b-a) > 1e-3 {
		t.Errorf("the noise does not repeat: %v and %v", a, b)
	}
}

func TestPick(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 1))
	seen := map[int]int{}
	for range 4000 {
		seen[pick(rng, 3, func(i int) float32 { return []float32{1, 0, 3}[i] })]++
	}
	if seen[1] != 0 || seen[2] < 2*seen[0] || seen[0] == 0 {
		t.Errorf("picked %v", seen)
	}
	if pick(rng, 2, func(int) float32 { return 0 }) != -1 {
		t.Error("picked something without weight")
	}
}

func TestMove(t *testing.T) {
	v := mover{mgl32.Vec3{100, 50, 7}, mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 0, 1})}
	in := stingray.Transform{PositionVec: mgl32.Vec3{10, 0, 2}, ScaleVec: mgl32.Vec3{1, 1, 1}}
	if got := v.move(in, false).PositionVec; got.Sub(mgl32.Vec3{100, 60, 9}).Len() > 1e-3 {
		t.Errorf("from the block: %v", got)
	}
	if got := v.move(in, true).PositionVec; got.Sub(mgl32.Vec3{100, 60, 2}).Len() > 1e-3 {
		t.Errorf("from the ground: %v", got)
	}
	s := placement{at: v.to.Vec2(), turn: math.Pi / 2}
	if got := s.local(mgl32.Vec2{100, 60}); got.Sub(mgl32.Vec2{10, 0}).Len() > 1e-3 {
		t.Errorf("back to the block: %v", got)
	}
}

func TestEasiestGoesRoundHill(t *testing.T) {
	const side = 11
	h, effort, busy := make([]float32, side*side), make([]float32, side*side), make([]bool, side*side)
	for i := range effort {
		effort[i] = 1
	}
	for y := 0; y < 9; y++ {
		h[y*side+5] = 30 // a wall with a gap at the end
	}
	path := easiest(side, h, effort, busy, nil, 2*side, 2*side+10)
	for _, i := range path {
		if h[i] != 0 {
			t.Fatalf("the path climbs the wall at %v", i)
		}
	}
}

func TestEasiestWithBrokenHeights(t *testing.T) {
	const side = 5
	h, effort := make([]float32, side*side), make([]float32, side*side)
	for i := range h {
		h[i] = float32(math.NaN())
	}
	if path := easiest(side, h, effort, make([]bool, side*side), nil, 7, 20); path != nil {
		t.Errorf("found %v", path)
	}
}
