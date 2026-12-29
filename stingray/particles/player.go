// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package particles

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
)

// Player plays an effect.
type Player struct {
	Effect  *Effect
	Time    float32
	systems []systemState
	rng     *rand.Rand

	// The rest is for Helldivers 2 only.
	Variables []mgl32.Vec3 // values of the effect's variables
	Wind      mgl32.Vec3   // metres per second
	Moving    mgl32.Vec3   // of the effect itself, metres per second; the view goes with it
	Floor     bool         // particles that collide bounce off z = 0
	lifetime  float32
	seed      uint64
}

type systemState struct {
	particles [][]float32 // channels by offset / 4
	pending   []float32   // per operation: fraction of a particle still to emit
	age, life int         // channels

	born  [][]float32 // new in this step (Helldivers 2)
	count int         // born since the start
	noise int
}

func NewPlayer(e *Effect) *Player {
	p := &Player{Effect: e, Floor: true}
	for _, v := range e.Variables {
		p.Variables = append(p.Variables, v.Value)
	}
	p.Restart()
	return p
}

func (p *Player) Restart() {
	p.Time = 0
	p.rng = rand.New(rand.NewPCG(1, 2+p.seed)) // the same every time
	p.systems = make([]systemState, len(p.Effect.Systems))
	for i := range p.systems {
		st := &p.systems[i]
		st.pending = make([]float32, len(p.Effect.Systems[i].Sim))
		st.age, st.life = -1, -1
		for _, op := range p.Effect.Systems[i].Sim {
			if op.Type == SimAge { // the same number in both games
				st.age, st.life = int(op.arg(0)/4), int(op.arg(1)/4)
				if p.Effect.HD2 {
					st.life = op.offset(2)
				}
			}
		}
		st.noise = 7 * i
	}
	if p.Effect.HD2 {
		p.lifetime = p.random(p.Effect.LifetimeMin, p.Effect.Lifetime)
		p.emitTimedHD2(-1, 0)
		p.Trigger(EventAny)
		p.joinBorn()
		return
	}
	p.emit(-1, 0)
}

// Count returns the number of living particles.
func (p *Player) Count() (n int) {
	for i := range p.systems {
		n += len(p.systems[i].particles)
	}
	return n
}

// Done tells whether nothing is left to see and nothing more will come.
func (p *Player) Done() bool {
	if p.Count() > 0 {
		return false
	}
	if p.Effect.HD2 {
		return p.doneHD2()
	}
	for i := range p.Effect.Systems {
		s := &p.Effect.Systems[i]
		if s.MaxParticles == 0 {
			continue
		}
		for _, op := range s.Sim {
			switch op.Type {
			case SimEmitRate:
				if p.Time < p.Effect.Lifetime {
					return false
				}
			case SimEmitBurst:
				for k := range curvePoints {
					if t := op.Float(2 * k); op.arg(2*k+1) > 0 && t >= p.Time && t < p.Effect.Lifetime {
						return false
					}
				}
			}
		}
	}
	return true
}

func (p *Player) random(lo, hi float32) float32 { return lo + (hi-lo)*p.rng.Float32() }

func (p *Player) randomVec(lo, hi mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{p.random(lo[0], hi[0]), p.random(lo[1], hi[1]), p.random(lo[2], hi[2])}
}

func getChannel(c []float32, i int) float32 {
	if i < 0 || i >= len(c) {
		return 0
	}
	return c[i]
}

func setChannel(c []float32, offset uint32, v float32) {
	if i := int(offset / 4); i < len(c) {
		c[i] = v
	}
}

func getVec(c []float32, offset uint32) mgl32.Vec3 {
	i := int(offset / 4)
	return mgl32.Vec3{getChannel(c, i), getChannel(c, i+1), getChannel(c, i+2)}
}

func setVec(c []float32, offset uint32, v mgl32.Vec3) {
	for i := range uint32(3) {
		setChannel(c, offset+4*i, v[i])
	}
}

// maxStep keeps the simulation stable when frames take long.
const maxStep = 1. / 30

// Step moves the effect on by dt seconds.
func (p *Player) Step(dt float32) {
	dt = min(dt, 0.25)
	for dt > 0 {
		step := min(dt, maxStep)
		p.step(step)
		dt -= step
	}
}

func (p *Player) step(dt float32) {
	if p.Effect.HD2 {
		p.stepHD2(dt)
		return
	}
	from := p.Time
	p.Time += dt
	for i := range p.systems {
		s, st := &p.Effect.Systems[i], &p.systems[i]
		alive := st.particles[:0]
		for _, c := range st.particles {
			if p.simulate(s, st, c, dt) {
				alive = append(alive, c)
			}
		}
		clear(st.particles[len(alive):])
		st.particles = alive
	}
	p.emit(from, dt)
}

// emit adds the particles that begin after from, up to now.
func (p *Player) emit(from, dt float32) {
	if from >= p.Effect.Lifetime {
		return
	}
	for i := range p.systems {
		s, st := &p.Effect.Systems[i], &p.systems[i]
		for k, op := range s.Sim {
			n := 0
			switch op.Type {
			case SimEmitRate:
				at := float32(0)
				if p.Effect.Lifetime > 0 {
					at = p.Time / p.Effect.Lifetime
				}
				st.pending[k] += dt * p.random(op.Float(0), op.Float(1)) * op.curve(2, 2+curvePoints, 1).At(at)
				n = int(st.pending[k])
				st.pending[k] -= float32(n)
			case SimEmitBurst:
				for b := range curvePoints {
					if t := op.Float(2 * b); t > from && t <= p.Time {
						n += int(min(op.arg(2*b+1), s.MaxParticles))
					}
				}
			}
			for range n {
				if len(st.particles) >= int(s.MaxParticles) {
					break
				}
				st.particles = append(st.particles, p.spawn(s))
			}
		}
	}
}

func (p *Player) spawn(s *System) []float32 {
	c := make([]float32, s.Stride/4)
	for _, op := range s.Init {
		switch op.Type {
		case InitRandom:
			setChannel(c, op.arg(0), p.random(op.Float(1), op.Float(2)))
		case InitConeVelocity:
			dir := op.Vec3(5)
			if dir.Len() < 1e-6 {
				dir = mgl32.Vec3{0, 0, 1}
			}
			side, up := perpendicular(dir.Normalize())
			tilt, turn := float64(p.random(op.Float(3), op.Float(4))), p.rng.Float64()*2*math.Pi
			sin := float32(math.Sin(tilt))
			v := dir.Normalize().Mul(float32(math.Cos(tilt))).
				Add(side.Mul(sin * float32(math.Cos(turn)))).
				Add(up.Mul(sin * float32(math.Sin(turn))))
			setVec(c, op.arg(0), v.Mul(p.random(op.Float(1), op.Float(2))))
		case InitPoint:
			setVec(c, 0, op.Vec3(0))
		case InitBox, InitBoxVelocity, InitDirection:
			setVec(c, op.arg(0), p.randomVec(op.Vec3(1), op.Vec3(4)))
		case InitFrame:
			first, last := op.arg(1), op.arg(2)
			if last >= first && last < 1<<16 {
				setChannel(c, op.arg(0), float32(first+p.rng.Uint32N(last-first+1)))
			}
		case InitAxes:
			normal := p.randomVec(op.Vec3(2), op.Vec3(5))
			if normal.Len() < 1e-6 {
				normal = mgl32.Vec3{0, 0, 1}
			}
			side, up := perpendicular(normal.Normalize())
			setVec(c, op.arg(0), side)
			setVec(c, op.arg(1), up)
		case InitCylinder:
			sin, cos := math.Sincos(float64(p.random(op.Float(5), op.Float(6))))
			r := p.random(op.Float(1), op.Float(2))
			setVec(c, op.arg(0), mgl32.Vec3{r * float32(cos), r * float32(sin), p.random(op.Float(3), op.Float(4))})
		case InitRadial:
			out := getVec(c, op.arg(0))
			out[2] = 0
			if out.Len() < 1e-6 {
				sin, cos := math.Sincos(p.rng.Float64() * 2 * math.Pi)
				out = mgl32.Vec3{float32(cos), float32(sin), 0}
			}
			out = out.Normalize()
			side := mgl32.Vec3{-out[1], out[0], 0}
			v := out.Mul(p.random(op.Float(2), op.Float(3))).
				Add(mgl32.Vec3{0, 0, p.random(op.Float(4), op.Float(5))}).
				Add(side.Mul(p.random(op.Float(6), op.Float(7))))
			setVec(c, op.arg(1), v)
		case InitPoints:
			if n := (len(op.Args) - 6) / 6; n > 0 {
				setVec(c, op.arg(0), op.Vec3(6+6*p.rng.IntN(n)))
			}
		case InitNumber:
			setChannel(c, op.arg(0), op.Float(1))
		case InitUp:
			setVec(c, op.arg(0), op.Vec3(1))
		}
	}
	return c
}

// perpendicular returns two directions at right angles to n and to each other.
func perpendicular(n mgl32.Vec3) (side, up mgl32.Vec3) {
	side = mgl32.Vec3{0, 0, 1}.Cross(n)
	if side.Len() < 1e-3 {
		side = mgl32.Vec3{1, 0, 0}
	}
	side = side.Normalize()
	return side, n.Cross(side)
}

// simulate returns false if the particle's life is over.
func (p *Player) simulate(s *System, st *systemState, c []float32, dt float32) bool {
	life := getChannel(c, st.life)
	at := func() float32 {
		if life <= 0 {
			return 1
		}
		return getChannel(c, st.age) / life
	}
	move := func(op Op, scale float32) {
		setVec(c, op.arg(0), getVec(c, op.arg(0)).Add(getVec(c, op.arg(1)).Mul(dt*scale)))
	}
	for _, op := range s.Sim {
		switch op.Type {
		case SimAge:
			age := getChannel(c, st.age) + dt
			if age >= life {
				return false
			}
			setChannel(c, op.arg(0), age)
		case SimMove:
			move(op, 1)
		case SimMoveCurve:
			move(op, op.curve(4, 4+curvePoints, 1).At(at()))
		case SimMoveCurveAxes:
			move(op, op.curve(6, 6+curvePoints, 1).At(at()))
		case SimAccelerate:
			setVec(c, op.arg(0), getVec(c, op.arg(0)).Add(op.Vec3(1).Mul(dt)))
		case SimFrame:
			first, n := float32(op.arg(3)), float32(op.arg(4))-float32(op.arg(3))+1
			frame := at() * n
			if fps := op.Float(6); op.arg(5) != 0 && fps > 0 {
				frame = getChannel(c, st.age) * fps
			}
			if n > 0 {
				setChannel(c, op.arg(0), first+float32(math.Mod(math.Floor(float64(frame)), float64(n))))
			}
		case SimSpin:
			speed := getChannel(c, int(op.arg(1)/4)) * op.curve(4, 4+curvePoints, 1).At(at())
			setChannel(c, op.arg(0), getChannel(c, int(op.arg(0)/4))+speed*dt)
		case SimFieldSample:
			setVec(c, op.arg(1), turbulence(getVec(c, op.arg(0)), p.Time))
		case SimFieldApply:
			setVec(c, op.arg(1), getVec(c, op.arg(1)).Add(getVec(c, op.arg(0)).Mul(op.Float(2)*dt)))
		}
	}
	return true
}

// turbulence stands in for the game's vector fields.
func turbulence(pos mgl32.Vec3, t float32) mgl32.Vec3 {
	sin := func(f float32) float32 { return float32(math.Sin(float64(f))) }
	return mgl32.Vec3{
		sin(pos[1]*1.7+t) + 0.5*sin(pos[2]*3.1-t*1.3),
		sin(pos[2]*1.9+t*0.8) + 0.5*sin(pos[0]*2.7+t),
		sin(pos[0]*1.5-t*0.9) + 0.5*sin(pos[1]*3.3+t*1.1),
	}
}

// Alignment is the way a sprite is turned.
type Alignment uint8

const (
	FaceCamera Alignment = iota
	FixedAxes            // lies in the plane of AxisX and AxisY
	AlongAxis            // AxisY is up, the sprite turns around it to the camera
)

// Sprite is a visible particle. Positions are relative to the effect.
type Sprite struct {
	Position      mgl32.Vec3
	Width, Height float32
	Pivot         mgl32.Vec2 // the point of the sprite at Position, 0 to 1
	Rotation      float32
	Color         mgl32.Vec4 // colour times brightness, and opacity
	Frame         int        // of the texture's tiles
	HasFrame      bool
	Align         Alignment
	AxisX, AxisY  mgl32.Vec3

	// The rest is for Helldivers 2 only. Models use AxisX, AxisY and their cross product
	// as their own axes.
	Depth     float32
	Age, Life float32 // seconds
	Index     int     // of the particle, oldest first
	Trail     float32 // decals: a number that counts up from particle to particle
}

// Sprites calls f with every living particle as visualizer v of system s shows it.
func (p *Player) Sprites(s, v int, f func(Sprite)) {
	if p.Effect.HD2 {
		p.spritesHD2(s, v, f)
		return
	}
	sys, st := &p.Effect.Systems[s], &p.systems[s]
	vis := &sys.Visualizers[v]
	frameChannel := -1
	for _, op := range sys.Init {
		if op.Type == InitFrame {
			frameChannel = int(op.arg(0))
		}
	}
	for _, op := range sys.Sim {
		if op.Type == SimFrame {
			frameChannel = int(op.arg(0))
		}
	}
	vector := func(v mgl32.Vec3) mgl32.Vec3 { return sys.Transform.Mul4x1(v.Vec4(0)).Vec3() }
	for _, c := range st.particles {
		sp := Sprite{
			Position: sys.Transform.Mul4x1(getVec(c, 0).Vec4(1)).Vec3(),
			Width:    1, Height: 1,
			Pivot: mgl32.Vec2{0.5, 0.5},
			Color: mgl32.Vec4{1, 1, 1, 1},
		}
		at := func(age, life uint32) float32 {
			if l := getChannel(c, int(life/4)); l > 0 {
				return getChannel(c, int(age/4)) / l
			}
			return 0
		}
		var axes []mgl32.Vec3
		for _, op := range vis.Ops {
			switch op.Type {
			case VisCopyVector:
				if from := op.arg(0); from != 0 {
					axes = append(axes, vector(getVec(c, from)))
				}
			case VisConstant:
				if axis := op.arg(2); axis < 2 {
					sp.Pivot[axis] = op.Float(0)
				}
			case VisSize:
				size := getChannel(c, int(op.arg(0)/4)) * op.curve(4, 4+curvePoints, 1).At(at(op.arg(1), op.arg(2)))
				switch op.arg(25) {
				case 0:
					sp.Width = size
				case 1:
					sp.Height = size
				default:
					sp.Width, sp.Height = size, size
				}
			case VisFrame:
				sp.Frame, sp.HasFrame = int(getChannel(c, int(op.arg(0)/4))), true
			case VisColor, VisColorLight:
				t := at(op.arg(0), op.arg(1))
				sp.Color[3] = op.curve(2, 2+curvePoints, 1).At(t)
				brightness := float32(1. / 255)
				if op.arg(63) != 0 {
					brightness *= getChannel(c, int(op.arg(64)/4))
				}
				for i := range 3 {
					sp.Color[i] = op.curve(2+2*curvePoints, 2+3*curvePoints+i, 3).At(t) * brightness
				}
			case VisCopy:
				if int(op.arg(0)) == frameChannel {
					sp.Frame, sp.HasFrame = int(getChannel(c, frameChannel/4)), true
				} else {
					sp.Rotation = getChannel(c, int(op.arg(0)/4))
				}
			case VisAlign:
				if v := vector(getVec(c, op.arg(0))); v.Len() > 1e-6 {
					sp.Align, sp.AxisY = AlongAxis, v.Normalize()
				}
			case VisStretch:
				lo, hi := op.Float(2), op.Float(3)
				t := float32(1)
				if hi > lo {
					t = mgl32.Clamp((getVec(c, op.arg(0)).Len()-lo)/(hi-lo), 0, 1)
				}
				sp.Height *= op.Float(4) + (op.Float(5)-op.Float(4))*t
			}
		}
		switch {
		case len(axes) >= 2:
			sp.Align, sp.AxisX, sp.AxisY = FixedAxes, axes[0], axes[1]
		case len(axes) == 1 && axes[0].Len() > 1e-6 && sp.Align == FaceCamera:
			sp.Align, sp.AxisY = AlongAxis, axes[0].Normalize()
		}
		f(sp)
	}
}
