// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package particles

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// Playback of Helldivers 2's effects (FORK.md 180). Particles live in the effect's space:
// a system's placement is applied when a particle begins, so that gravity and wind keep
// their direction in turned systems. Whole numbers are kept as floats, as the drawing needs
// them that way.
//
// Left out: the world around the effect except a flat floor, the game's own wind (its
// strength is a setting), and messages to the game.

// EventAny is the name of the events that any trigger sets off.
var EventAny = stingray.ThinHash{Value: 0}

func (o Op) offset(i int) int {
	if v := o.arg(i); v != none {
		return int(v / 4)
	}
	return -1
}

func (o Op) vec(c []float32, i int) mgl32.Vec3 {
	if v := o.arg(i); v != none {
		return getVec(c, v)
	}
	return mgl32.Vec3{}
}

func putVec(c []float32, i uint32, v mgl32.Vec3) {
	if i != none {
		setVec(c, i, v)
	}
}

func put(c []float32, i uint32, v float32) {
	if i != none {
		setChannel(c, i, v)
	}
}

// Bezier reads Helldivers 2's kind of curve, which starts at argument i: 10 times, 10
// values, 10 times and 10 values of the points that bend it.
type Bezier struct {
	X, Y, Bend []float32
}

func (o Op) Bezier(i int) Bezier {
	var c Bezier
	for k := range curvePoints {
		x := o.Float(i + k)
		if k > 0 && x > 1000 {
			break
		}
		c.X = append(c.X, x)
		c.Y = append(c.Y, o.Float(i+curvePoints+k))
		c.Bend = append(c.Bend, o.Float(i+3*curvePoints+k))
	}
	return c
}

func (c Bezier) At(x float32) float32 { return evalBezier(c.X, c.Y, c.Bend, x) }

func evalBezier(xs, ys, bend []float32, x float32) float32 {
	n := len(xs)
	if n == 0 {
		return 1
	}
	if x <= xs[0] {
		return ys[0]
	}
	for i := 1; i < n; i++ {
		if x > xs[i] {
			continue
		}
		if xs[i] <= xs[i-1] {
			return ys[i]
		}
		t := (x - xs[i-1]) / (xs[i] - xs[i-1])
		return (1-t)*(1-t)*ys[i-1] + 2*t*(1-t)*bend[i-1] + t*t*ys[i]
	}
	return ys[n-1]
}

// bezierAt is Bezier(i).At(x) without the copies, for the loops over all particles.
func (o Op) bezierAt(i int, x float32) float32 {
	if i+curveWords > len(o.Args) {
		return 1
	}
	if x <= o.Float(i) {
		return o.Float(i + curvePoints)
	}
	for k := 1; k < curvePoints; k++ {
		x1 := o.Float(i + k)
		if x1 > 1000 {
			return o.Float(i + curvePoints + k - 1)
		}
		if x > x1 {
			continue
		}
		x0, y1 := o.Float(i+k-1), o.Float(i+curvePoints+k)
		if x1 <= x0 {
			return y1
		}
		t := (x - x0) / (x1 - x0)
		return (1-t)*(1-t)*o.Float(i+curvePoints+k-1) + 2*t*(1-t)*o.Float(i+3*curvePoints+k-1) + t*t*y1
	}
	return o.Float(i + 2*curvePoints - 1)
}

// colorAt reads a colour track (10 times, 10 colours from 0 to 255) at argument i.
func (o Op) colorAt(i int, x float32) mgl32.Vec3 {
	key := func(k int) mgl32.Vec3 { return o.Vec3(i + curvePoints + 3*k).Mul(1. / 255) }
	last := 0
	for k := range curvePoints {
		xk := o.Float(i + k)
		if xk > 1000 {
			break
		}
		if x <= xk {
			if k == 0 {
				return key(0)
			}
			x0 := o.Float(i + k - 1)
			if xk <= x0 {
				return key(k)
			}
			t := (x - x0) / (xk - x0)
			return key(k - 1).Mul(1 - t).Add(key(k).Mul(t))
		}
		last = k
	}
	return key(last)
}

// Events lists the names of the triggers that the game sets off in the effect.
func (p *Player) Events() []stingray.ThinHash {
	var names []stingray.ThinHash
	if !p.Effect.HD2 {
		return nil
	}
	for i := range p.Effect.Systems {
		for _, op := range p.Effect.Systems[i].Sim {
			if op.Type == SimHD2EmitOnEvent {
				if n := (stingray.ThinHash{Value: op.arg(0)}); !slices.Contains(names, n) {
					names = append(names, n)
				}
			}
		}
	}
	return names
}

// Trigger sets off the systems that wait for the named event; EventAny sets off all. In the
// game a trigger often does nothing by chance, here it's repeated until something comes.
func (p *Player) Trigger(name stingray.ThinHash) {
	if !p.Effect.HD2 {
		return
	}
	for range 50 {
		if p.trigger(name) > 0 {
			return
		}
	}
}

func (p *Player) trigger(name stingray.ThinHash) (particles int) {
	for i := range p.Effect.Systems {
		for _, op := range p.Effect.Systems[i].Sim {
			if op.Type != SimHD2EmitOnEvent {
				continue
			}
			if n := op.arg(0); n != 0 && name != EventAny && n != name.Value {
				continue
			}
			n := p.countBetween(op.arg(2), op.arg(3))
			p.emitHD2(int32(op.arg(1)), n, nil)
			particles += n
		}
	}
	return particles
}

// countBetween picks a number of particles. The lower limit can be negative, which makes
// it likely that there are none.
func (p *Player) countBetween(lo, hi uint32) int {
	a, b := int(int32(lo)), int(int32(hi))
	if b > a {
		a += p.rng.IntN(b - a + 1)
	}
	return max(a, 0)
}

// emitter is the particle that another particle comes from.
type emitter struct {
	position, velocity mgl32.Vec3
}

func (p *Player) emitHD2(system int32, n int, from *emitter) {
	if system < 0 || int(system) >= len(p.systems) || n <= 0 {
		return
	}
	s, st := &p.Effect.Systems[system], &p.systems[system]
	for range min(n, int(s.MaxParticles)-len(st.particles)-len(st.born)) {
		c := p.spawnHD2(s, st)
		if from != nil {
			if s.Position >= 0 {
				setVec(c, uint32(s.Position), getVec(c, uint32(s.Position)).Add(from.position))
			}
			if s.Velocity >= 0 {
				setVec(c, uint32(s.Velocity), getVec(c, uint32(s.Velocity)).Add(from.velocity))
			}
		}
		st.born = append(st.born, c) // joins the others after this step
	}
}

func (p *Player) effectTime() float32 {
	if p.lifetime <= 0 {
		return 0
	}
	return min(p.Time/p.lifetime, 1)
}

func (p *Player) stepHD2(dt float32) {
	from := p.Time
	p.Time += dt
	if from == 0 {
		from = -1 // bursts at 0 s
	}
	for i := range p.systems {
		s, st := &p.Effect.Systems[i], &p.systems[i]
		if p.Moving != (mgl32.Vec3{}) && s.Position >= 0 && !s.follows() {
			// Seen from the effect, what stays behind moves the other way.
			for _, c := range st.particles {
				setVec(c, uint32(s.Position), getVec(c, uint32(s.Position)).Sub(p.Moving.Mul(dt)))
			}
		}
		alive := st.particles[:0]
		for _, c := range st.particles {
			if p.simulateHD2(s, st, c, dt) {
				alive = append(alive, c)
			}
		}
		clear(st.particles[len(alive):])
		st.particles = alive
	}
	p.emitTimedHD2(from, dt)
	p.joinBorn()
}

// follows tells whether the particles stay with the effect when it moves.
func (s *System) follows() bool {
	return slices.ContainsFunc(s.Sim, func(op Op) bool { return op.Type == SimHD2Follow })
}

// NeedsMoving tells whether parts of the effect only show when it moves.
func (e *Effect) NeedsMoving() bool {
	return e.HD2 && slices.ContainsFunc(e.Systems, func(s System) bool {
		return s.MaxParticles > 0 && slices.ContainsFunc(s.Sim, func(op Op) bool { return op.Type == SimHD2EmitMoved })
	})
}

func (p *Player) joinBorn() {
	for i := range p.systems {
		st := &p.systems[i]
		st.particles = append(st.particles, st.born...)
		clear(st.born)
		st.born = st.born[:0]
	}
}

// emitTimedHD2 adds the particles that the effect's clock asks for.
func (p *Player) emitTimedHD2(from, dt float32) {
	if from >= p.lifetime {
		return
	}
	for i := range p.systems {
		st := &p.systems[i]
		for k, op := range p.Effect.Systems[i].Sim {
			switch op.Type {
			case SimHD2EmitRate:
				a := 2 + curveWords
				st.pending[k] += dt * p.random(op.Float(0), op.Float(1)) * op.bezierAt(2, p.effectTime()) * float32(op.arg(a+1))
				n := int(st.pending[k])
				st.pending[k] -= float32(n)
				p.emitHD2(int32(op.arg(a)), n, nil)
			case SimHD2EmitMoved:
				st.pending[k] += dt * p.Moving.Len() * op.Float(0)
				n := int(st.pending[k])
				st.pending[k] -= float32(n)
				p.emitHD2(int32(op.arg(1)), n, &emitter{velocity: p.Moving.Mul(op.Float(2))})
			case SimHD2EmitBurst:
				for b := range curvePoints {
					if t := op.Float(3 * b); t > from && t <= p.Time && t < p.lifetime {
						p.emitHD2(int32(op.arg(3*curvePoints+1)), p.countBetween(op.arg(3*b+1), op.arg(3*b+2))*int(min(op.arg(3*curvePoints+2), 1000)), nil)
					}
				}
			}
		}
	}
}

func (p *Player) doneHD2() bool {
	for i := range p.Effect.Systems {
		s := &p.Effect.Systems[i]
		if s.MaxParticles == 0 || p.Time >= p.lifetime {
			continue
		}
		for _, op := range s.Sim {
			switch op.Type {
			case SimHD2EmitRate:
				return false
			case SimHD2EmitMoved:
				if p.Moving != (mgl32.Vec3{}) {
					return false
				}
			case SimHD2EmitBurst:
				for b := range curvePoints {
					if t := op.Float(3 * b); op.arg(3*b+2) > 0 && t >= p.Time && t < p.lifetime {
						return false
					}
				}
			}
		}
	}
	return true
}

// variable returns the value of the effect's variable i.
func (p *Player) variable(i uint32) mgl32.Vec3 {
	if i < uint32(len(p.Variables)) {
		return p.Variables[i]
	}
	return mgl32.Vec3{}
}

func (p *Player) inCone(axis mgl32.Vec3, lo, hi float32) mgl32.Vec3 {
	if axis.Len() < 1e-6 {
		axis = mgl32.Vec3{0, 0, 1}
	}
	axis = axis.Normalize()
	side, up := perpendicular(axis)
	sinTilt, cosTilt := math.Sincos(float64(p.random(lo, hi)))
	sinTurn, cosTurn := math.Sincos(p.rng.Float64() * 2 * math.Pi)
	return axis.Mul(float32(cosTilt)).
		Add(side.Mul(float32(sinTilt * cosTurn))).
		Add(up.Mul(float32(sinTilt * sinTurn)))
}

func (p *Player) onSphere() mgl32.Vec3 {
	z := p.random(-1, 1)
	sin, cos := math.Sincos(p.rng.Float64() * 2 * math.Pi)
	r := sqrt32(1 - z*z)
	return mgl32.Vec3{r * float32(cos), r * float32(sin), z}
}

// randomAxes reads three angle ranges and an axis from argument i on, and returns that axis
// and two more at right angles to it, all turned: first around y (third angle), then around
// x (second), then around z (first). Worked out from effects in which a flame has to follow
// its sparks and a footprint has to lie flat.
func (p *Player) randomAxes(op Op, i int) (axis, up, side mgl32.Vec3) {
	a, b, c := p.random(op.Float(i), op.Float(i+1)), p.random(op.Float(i+2), op.Float(i+3)), p.random(op.Float(i+4), op.Float(i+5))
	q := mgl32.QuatRotate(a, mgl32.Vec3{0, 0, 1}).
		Mul(mgl32.QuatRotate(b, mgl32.Vec3{1, 0, 0})).
		Mul(mgl32.QuatRotate(c, mgl32.Vec3{0, 1, 0}))
	axis = normalizeOr(op.Vec3(i+6), mgl32.Vec3{0, 0, 1})
	if abs32(axis[0]) > abs32(axis[1]) || axis[1] == 0 {
		up = mgl32.Vec3{-axis[2], 0, axis[0]}
	} else {
		up = mgl32.Vec3{0, -axis[2], axis[1]}
	}
	up = up.Normalize()
	return q.Rotate(axis), q.Rotate(up), q.Rotate(up.Cross(axis))
}

func normalizeOr(v, or mgl32.Vec3) mgl32.Vec3 {
	if l := v.Len(); l > 1e-6 {
		return v.Mul(1 / l)
	}
	return or
}

func (p *Player) spawnHD2(s *System, st *systemState) []float32 {
	c := make([]float32, s.Stride/4)
	st.count++
	turn := func(v mgl32.Vec3) mgl32.Vec3 { return s.Transform.Mul4x1(v.Vec4(0)).Vec3() }
	turnUnless := func(world uint32, v mgl32.Vec3) mgl32.Vec3 {
		if world != 0 {
			return v
		}
		return turn(v)
	}
	place := func(channel uint32, v mgl32.Vec3) {
		if int64(channel) == int64(s.Position) {
			v = s.Transform.Mul4x1(v.Vec4(1)).Vec3()
		}
		putVec(c, channel, v)
	}
	now := p.effectTime()
	placed := s.Position < 0
	for _, op := range s.Init {
		to := op.arg(0)
		if int64(to) == int64(s.Position) {
			placed = true
		}
		switch op.Type {
		case InitHD2Zero, InitHD2ZeroVector:
			if op.Type == InitHD2ZeroVector && int64(to) == int64(s.Position) {
				place(to, mgl32.Vec3{})
			}
		case InitHD2Random:
			put(c, to, p.random(op.Float(1), op.Float(2)))
		case InitHD2Number:
			put(c, to, op.Float(1))
		case InitHD2ConeVelocity:
			v := p.inCone(op.Vec3(5), op.Float(3), op.Float(4)).Mul(p.random(op.Float(1), op.Float(2)) * op.bezierAt(8, now))
			putVec(c, to, turnUnless(op.arg(8+curveWords), v))
		case InitHD2Sphere:
			place(to, p.onSphere().Mul(p.random(op.Float(1), op.Float(2))))
		case InitHD2SphereOverTime:
			place(to, p.onSphere().Mul(p.random(op.Float(2), op.Float(3))*op.bezierAt(4, now)))
		case InitHD2Box:
			place(to, p.randomVec(op.Vec3(1), op.Vec3(4)))
		case InitHD2BoxOnGround:
			v := s.Transform.Mul4x1(p.randomVec(op.Vec3(1), op.Vec3(4)).Vec4(1)).Vec3()
			v[2] = 0
			putVec(c, to, v)
		case InitHD2Frame:
			first, last := op.arg(1), op.arg(2)
			if last >= first && last < 1<<24 {
				put(c, to, float32(first+p.rng.Uint32N(last-first+1)))
			}
		case InitHD2Copy:
			for i := uint32(0); i+4 <= min(op.arg(2), 64); i += 4 {
				put(c, op.arg(1)+i, getChannel(c, int((to+i)/4)))
			}
		case InitHD2BoxVelocity:
			v := p.randomVec(op.Vec3(1), op.Vec3(4)).Mul(op.bezierAt(7, now))
			putVec(c, to, turnUnless(op.arg(7+curveWords), v))
		case InitHD2Axes:
			up := normalizeOr(p.randomVec(op.Vec3(2), op.Vec3(5)), mgl32.Vec3{0, 0, 1})
			side, _ := perpendicular(up)
			putVec(c, to, turn(up))
			putVec(c, op.arg(1), turn(side))
		case InitHD2Direction:
			v := normalizeOr(p.randomVec(op.Vec3(1), op.Vec3(4)), mgl32.Vec3{0, 0, 1})
			putVec(c, to, turnUnless(op.arg(7), v))
		case InitHD2FixedDirection:
			putVec(c, to, turn(op.Vec3(1)))
		case InitHD2ConeDirection:
			putVec(c, to, turn(p.inCone(op.Vec3(3), op.Float(1), op.Float(2))))
		case InitHD2Cylinder, InitHD2CylinderOnGround:
			sin, cos := math.Sincos(float64(p.random(op.Float(5), op.Float(6))))
			r := p.random(op.Float(1), op.Float(2))
			v := mgl32.Vec3{r * float32(cos), r * float32(sin), p.random(op.Float(3), op.Float(4))}
			if op.Type == InitHD2CylinderOnGround {
				v = s.Transform.Mul4x1(v.Vec4(1)).Vec3()
				v[2] = 0
				putVec(c, to, v)
			} else {
				place(to, v)
			}
		case InitHD2Radial:
			// The position is placed already; go back to the system's own space.
			at := getVec(c, to)
			if int64(to) == int64(s.Position) {
				at = at.Sub(s.Transform.Col(3).Vec3())
				at = s.Transform.Mat3().Transpose().Mul3x1(at)
			}
			at[2] = 0
			out := at
			if out.Len() < 1e-6 {
				sin, cos := math.Sincos(p.rng.Float64() * 2 * math.Pi)
				out = mgl32.Vec3{float32(cos), float32(sin), 0}
			}
			out = out.Normalize()
			v := out.Mul(p.random(op.Float(2), op.Float(3))).
				Add(mgl32.Vec3{0, 0, p.random(op.Float(4), op.Float(5))}).
				Add(mgl32.Vec3{-out[1], out[0], 0}.Mul(p.random(op.Float(6), op.Float(7))))
			putVec(c, op.arg(1), turnUnless(op.arg(8+curveWords), v.Mul(op.bezierAt(8, now))))
		case InitHD2BetweenVariables:
			a, b := p.variable(op.arg(1)), p.variable(op.arg(2))
			putVec(c, to, a.Add(b.Sub(a).Mul(p.rng.Float32())))
		case InitHD2Counter:
			put(c, to, float32(st.count-1))
		case InitHD2CountUp:
			put(c, to, float32(st.count-1)*op.Float(1))
		case InitHD2Orientation:
			axis, up, side := p.randomAxes(op, 3)
			putVec(c, op.arg(0), turn(axis))
			putVec(c, op.arg(1), turn(up))
			putVec(c, op.arg(2), turn(side))
		case InitHD2OrientationSpin:
			axis, up, side := p.randomAxes(op, 2)
			putQuat(c, to, mgl32.Mat4ToQuat(mgl32.Mat4FromCols(side.Vec4(0), up.Vec4(0), axis.Vec4(0), mgl32.Vec4{3: 1})))
			putVec(c, op.arg(1), normalizeOr(op.Vec3(8), mgl32.Vec3{0, 0, 1}).Mul(p.random(op.Float(11), op.Float(12))))
		}
	}
	if !placed {
		place(uint32(s.Position), mgl32.Vec3{})
	}
	return c
}

func putQuat(c []float32, i uint32, q mgl32.Quat) {
	putVec(c, i, q.V)
	put(c, i+12, q.W)
}

func getQuat(c []float32, i uint32) mgl32.Quat {
	q := mgl32.Quat{V: getVec(c, i), W: getChannel(c, int(i/4)+3)}
	if q.Len() < 1e-6 {
		return mgl32.QuatIdent()
	}
	return q.Normalize()
}

// rate returns the value of the multiplier channel in argument i, 1 if there is none.
func (o Op) rate(c []float32, i int) float32 {
	if at := o.offset(i); at >= 0 && i < len(o.Args) {
		return getChannel(c, at)
	}
	return 1
}

// simulateHD2 returns false if the particle's life is over.
func (p *Player) simulateHD2(s *System, st *systemState, c []float32, dt float32) bool {
	life := getChannel(c, st.life)
	before := getChannel(c, st.age)
	fraction := func(age float32) float32 {
		if life <= 0 {
			return 1
		}
		return min(age/life, 1)
	}
	at := fraction(before)
	velocity := func() mgl32.Vec3 {
		if s.Velocity < 0 {
			return mgl32.Vec3{}
		}
		return getVec(c, uint32(s.Velocity))
	}
	emit := func(position, velocity int, op Op, target uint32, n int, keep float32) {
		if n > 0 {
			p.emitHD2(int32(target), n, &emitter{op.vec(c, position), op.vec(c, velocity).Mul(keep)})
		}
	}
	count := func(op Op, channel int, more float32) int {
		i := op.offset(channel)
		if i < 0 || i >= len(c) {
			return 0
		}
		c[i] += more
		n := int(max(c[i], 0))
		c[i] -= float32(n)
		return n
	}
	spin := func(op Op, around mgl32.Vec3, angle float32) {
		q := mgl32.QuatRotate(angle, normalizeOr(around, mgl32.Vec3{0, 0, 1}))
		for i := range 3 {
			putVec(c, op.arg(i), q.Rotate(op.vec(c, i)))
		}
	}
	dying := false
	for _, op := range s.Sim {
		switch op.Type {
		case SimHD2Age:
			age := before + dt
			if age >= life {
				// Do what is left of its life, so that short-lived ones still emit.
				dying, age, dt = true, life, max(life-before, 0)
			}
			put(c, op.arg(0), age)
			at = fraction(age)
		case SimHD2Move:
			putVec(c, op.arg(0), op.vec(c, 0).Add(op.vec(c, 1).Mul(dt*op.rate(c, 2))))
		case SimHD2MoveCurve:
			putVec(c, op.arg(0), op.vec(c, 0).Add(op.vec(c, 1).Mul(dt*op.bezierAt(4, at))))
		case SimHD2Accelerate:
			pull := op.Vec3(1).Mul(op.rate(c, 4))
			if op.arg(5) != 0 {
				pull = s.Transform.Mul4x1(pull.Vec4(0)).Vec3()
			}
			putVec(c, op.arg(0), op.vec(c, 0).Add(pull.Mul(dt)))
		case SimHD2Frame:
			first, last := op.arg(1), op.arg(2)
			if n := float64(last) - float64(first) + 1; n > 0 {
				frame := math.Floor(float64(getChannel(c, st.age) * op.Float(4)))
				if op.arg(3) != 0 {
					frame = math.Mod(frame, n)
				}
				put(c, op.arg(0), float32(float64(first)+min(frame, n-1)))
			}
		case SimHD2Spin:
			put(c, op.arg(0), getChannel(c, op.offset(0))+getChannel(c, op.offset(1))*op.bezierAt(4, at)*dt)
		case SimHD2EmitPerSecond:
			emit(0, 4, op, op.arg(3), count(op, 1, op.Float(2)*dt), op.Float(5))
		case SimHD2EmitPerMetre:
			emit(0, 8, op, op.arg(6), count(op, 4, op.vec(c, 8).Len()*op.Float(5)*dt), op.Float(9))
		case SimHD2EmitTimeline:
			then, now := before, before+dt // seconds
			if before == 0 {
				then = -1
			}
			for i := range curvePoints {
				g := 4 + 6*i
				if t := op.Float(g); t > then && t <= now {
					emit(0, 1, op, op.arg(g+4), p.countBetween(op.arg(g+1), op.arg(g+2)), p.random(op.Float(g+3), op.Float(g+5)))
				}
			}
		case SimHD2Beam:
			a, b := p.variable(op.arg(3)), p.variable(op.arg(4))
			along := b.Sub(a)
			putVec(c, op.arg(0), a)
			putVec(c, op.arg(1), normalizeOr(along, mgl32.Vec3{0, 1, 0}))
			put(c, op.arg(2), along.Len())
		case SimHD2FromVariable:
			put(c, op.arg(0), p.variable(op.arg(1))[min(op.arg(2), 2)])
		case SimHD2Multiply:
			put(c, op.arg(0), getChannel(c, op.offset(0))*getChannel(c, op.offset(1)))
		case SimHD2Orbit:
			curve := op.bezierAt(6, at)
			axis := normalizeOr(s.Transform.Col(2).Vec3(), mgl32.Vec3{0, 0, 1})
			center := s.Transform.Col(3).Vec3()
			q := mgl32.QuatRotate(getChannel(c, op.offset(2))*curve*dt, axis)
			putVec(c, op.arg(0), center.Add(q.Rotate(op.vec(c, 0).Sub(center))))
			putVec(c, op.arg(1), q.Rotate(op.vec(c, 1)))
		case SimHD2SampleWind:
			noise := turbulence(op.vec(c, 0).Mul(0.5), p.Time*0.7+float32(st.noise))
			putVec(c, op.arg(1), noise.Mul(op.bezierAt(4, at)))
		case SimHD2ApplyWind:
			// Drag towards the moving air. Its strength is the third number of the operation.
			v := op.vec(c, 1)
			air := p.Wind.Add(op.vec(c, 0).Mul(op.Float(3)))
			putVec(c, op.arg(1), v.Add(air.Mul(op.Float(2)*dt)))
		case SimHD2Drag:
			slow := op.Float(3) * op.bezierAt(4, at) * op.rate(c, 4+curveWords)
			putVec(c, op.arg(0), op.vec(c, 0).Mul(float32(math.Exp(-float64(slow*dt)))))
		case SimHD2SpinAxes:
			angle := getChannel(c, op.offset(3)) * op.bezierAt(8, at) * dt
			spin(op, op.vec(c, int(min(op.arg(5), 2))), angle)
		case SimHD2Tumble:
			angle := getChannel(c, op.offset(3)) * op.bezierAt(9, at) * dt
			spin(op, op.vec(c, 0).Add(op.vec(c, 1)).Add(op.vec(c, 2)), angle)
		case SimHD2FaceVelocity:
			if v := op.vec(c, 0); v.Len() > 1e-4 {
				up := v.Normalize()
				side := op.vec(c, 2)
				side = side.Sub(up.Mul(side.Dot(up)))
				if side.Len() < 1e-3 {
					side, _ = perpendicular(up)
				}
				putVec(c, op.arg(1), up)
				putVec(c, op.arg(2), side.Normalize())
			}
		case SimHD2ApplySpin:
			if v := op.vec(c, 1); v.Len() > 1e-6 && op.arg(0) != none {
				q := mgl32.QuatRotate(v.Len()*dt, v.Normalize())
				putQuat(c, op.arg(0), q.Mul(getQuat(c, op.arg(0))))
			}
		}
	}
	if p.Floor && s.Collides && s.Position >= 0 && s.Velocity >= 0 {
		at, v := getVec(c, uint32(s.Position)), velocity()
		if at[2] < 0 && v[2] < 0 {
			for _, op := range s.Sim {
				if op.Type == SimHD2CollisionReact {
					at[2] = 0
					p.emitHD2(int32(op.arg(1)), 1, &emitter{position: at})
					return false
				}
			}
			at[2] = 0
			setVec(c, uint32(s.Position), at)
			if v[2] = -v[2] * 0.35; v[2] < 0.3 {
				v = mgl32.Vec3{} // comes to rest
			}
			setVec(c, uint32(s.Velocity), mgl32.Vec3{v[0] * 0.6, v[1] * 0.6, v[2]})
		}
	}
	return !dying
}

// spritesHD2 fills in the vertex of every living particle, as the game does for its shaders.
func (p *Player) spritesHD2(s, v int, f func(Sprite)) {
	sys, st := &p.Effect.Systems[s], &p.systems[s]
	vis := &sys.Visualizers[v]
	now := p.effectTime()
	for index, c := range st.particles {
		var out [numSlots + 1]mgl32.Vec4 // the last one takes what isn't known
		out[SlotColor] = mgl32.Vec4{1, 1, 1, 1}
		out[SlotSize] = mgl32.Vec4{1, 1, 1, 1}
		set := func(to uint32, more int, value float32) {
			pl, ok := vis.places[to]
			if !ok {
				return
			}
			if i := int(pl.component) + more; i < 4 {
				out[pl.slot][i] = value
			}
		}
		setVec3 := func(to uint32, v mgl32.Vec3) {
			for i := range 3 {
				set(to, i, v[i])
			}
		}
		life := func(op Op) float32 {
			if l := getChannel(c, op.offset(1)); l > 0 {
				return min(getChannel(c, op.offset(0))/l, 1)
			}
			return 0
		}
		sizes, stretch := [3]bool{}, float32(1)
		for _, op := range vis.Ops {
			switch op.Type {
			case VisHD2CopyVector:
				setVec3(op.arg(1), op.vec(c, 0))
			case VisHD2Constant:
				set(op.arg(1), int(op.arg(2)), op.Float(0))
			case VisHD2ConstantAll:
				if slot := vis.places[op.arg(1)].slot; slot == SlotSize {
					for i := range int(min(op.arg(2), 4)) {
						set(op.arg(1), i, op.Float(0))
					}
				} // else white, given as raw bytes
			case VisHD2Size:
				x := now
				if op.arg(4+curveWords) == 0 {
					if l := getChannel(c, op.offset(2)); l > 0 {
						x = min(getChannel(c, op.offset(1))/l, 1)
					}
				}
				size := getChannel(c, op.offset(0)) * op.bezierAt(4, x)
				if axis := op.arg(5 + curveWords); axis < 3 {
					set(op.arg(3), int(axis), size)
					sizes[axis] = true
				} else {
					for i := range 3 {
						out[SlotSize][i] = size
						sizes[i] = true
					}
				}
			case VisHD2Color:
				x := life(op)
				alpha := op.bezierAt(2, x) * op.bezierAt(2+curveWords, now)
				a := 2 + 3*curveWords // colour time, to, format, brightness, has brightness
				y := x
				if i := op.offset(a); i >= 0 {
					y = getChannel(c, i)
				}
				color := op.colorAt(2+2*curveWords, y)
				if op.arg(a+4) != 0 {
					color = color.Mul(getChannel(c, op.offset(a+3)))
				}
				out[SlotColor] = color.Vec4(sqrt32(alpha))
			case VisHD2ColorLight:
				x := life(op)
				a := 2 + 2*curveWords // colour time, to, has brightness, brightness
				y := x
				if i := op.offset(a); i >= 0 {
					y = getChannel(c, i)
				}
				color := op.colorAt(2+curveWords, y)
				if op.arg(a+2) != 0 {
					color = color.Mul(getChannel(c, op.offset(a+3)))
				}
				out[SlotColor] = color.Vec4(sqrt32(op.bezierAt(2, x)))
			case VisHD2ColorCurves:
				x := life(op)
				out[SlotColor] = mgl32.Vec4{op.bezierAt(2, x), op.bezierAt(2+curveWords, x), op.bezierAt(2+2*curveWords, x), sqrt32(op.bezierAt(2+3*curveWords, x))}
			case VisHD2Copy:
				set(op.arg(1), int(op.arg(2)), getChannel(c, op.offset(0)))
				if pl, ok := vis.places[op.arg(1)]; ok && pl.slot == SlotSize && int(pl.component)+int(op.arg(2)) < 3 {
					sizes[int(pl.component)+int(op.arg(2))] = true
				}
			case VisHD2Stretch:
				lo, hi, t := op.Float(2), op.Float(3), float32(1)
				if hi > lo {
					t = mgl32.Clamp((op.vec(c, 0).Len()-lo)/(hi-lo), 0, 1)
				}
				stretch *= op.Float(4) + (op.Float(5)-op.Float(4))*t
			case VisHD2Direction:
				setVec3(op.arg(1), normalizeOr(op.vec(c, 0), mgl32.Vec3{0, 0, 1}))
			case VisHD2TurnAxes:
				axis := normalizeOr(op.Vec3(3), mgl32.Vec3{0, 0, 1})
				side, up := perpendicular(axis)
				q := mgl32.QuatRotate(getChannel(c, op.offset(0)), axis)
				side, up = q.Rotate(side), q.Rotate(up)
				if op.arg(6) != 0 {
					side = sys.Transform.Mul4x1(side.Vec4(0)).Vec3()
					up = sys.Transform.Mul4x1(up.Vec4(0)).Vec3()
				}
				setVec3(op.arg(1), up)
				setVec3(op.arg(2), side)
			case VisHD2AgeLife:
				set(op.arg(2), 0, getChannel(c, op.offset(0)))
				set(op.arg(2), 1, getChannel(c, op.offset(1)))
			case VisHD2Orientation:
				if op.arg(0) != none {
					q := getQuat(c, op.arg(0))
					setVec3(op.arg(1), q.Rotate(mgl32.Vec3{0, 1, 0}))
					setVec3(op.arg(2), q.Rotate(mgl32.Vec3{1, 0, 0}))
				}
			}
		}
		size := out[SlotSize]
		if !sizes[2] {
			size[2] = size[0]
		}
		sp := Sprite{
			Position: out[SlotPosition].Vec3(),
			Width:    size[0],
			Height:   size[1] * stretch,
			Depth:    size[2],
			Pivot:    mgl32.Vec2{0.5, 0.5},
			Rotation: out[SlotRotation][0],
			Color:    out[SlotColor],
			Frame:    int(out[SlotFrame][0]),
			HasFrame: vis.has[SlotFrame],
			Age:      out[SlotAgeLife][0],
			Life:     out[SlotAgeLife][1],
			Index:    index,
			Trail:    out[SlotFrame2][0],
		}
		up, side := out[SlotUp].Vec3(), out[SlotSide].Vec3()
		switch {
		case vis.has[SlotUp] && vis.has[SlotSide] && up.Len() > 1e-6 && side.Len() > 1e-6:
			sp.Align, sp.AxisX, sp.AxisY = FixedAxes, side.Normalize(), up.Normalize()
		case vis.has[SlotUp] && up.Len() > 1e-6:
			sp.Align, sp.AxisY = AlongAxis, up.Normalize()
		}
		f(sp)
	}
}

// RestartVaried starts the effect again with other random numbers, as every play in the
// game has.
func (p *Player) RestartVaried() {
	p.seed++
	p.Restart()
}

// Copy returns a player with the same settings, which does the same from the start.
func (p *Player) Copy() *Player {
	c := NewPlayer(p.Effect)
	c.Variables, c.Wind, c.Moving, c.Floor, c.seed = slices.Clone(p.Variables), p.Wind, p.Moving, p.Floor, p.seed
	c.Restart()
	return c
}

func abs32(x float32) float32 { return float32(math.Abs(float64(x))) }
