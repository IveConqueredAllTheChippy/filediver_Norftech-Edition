// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package camera_shake reads camera_shake files: how the camera (and the controller) shakes
// for an explosion, a shot or a landing (FORK.md 213).
package camera_shake

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

// Wave is how a channel moves.
type Wave uint8

const WaveConstant Wave = 3 // values 0 to 2 all play as a sine

func (w Wave) String() string {
	if w == WaveConstant {
		return "constant"
	}
	return "sine"
}

// Channel is one of the six movements: a rotation in radians or a shift in metres.
type Channel struct {
	Strength  float32
	Frequency float32 // swings per second
	Wave      Wave
	FromStart uint8 // 1: the swing begins with the shake; 0: it follows the world clock
	_         uint16
}

// Rumble is the controller vibration.
type Rumble struct {
	Mode           uint32 // 0 none, 1 and 2 two motors, 3 split by direction
	Envelopes      [2]Envelope
	PulseFrequency [2]float32
	Phase          [2]float32
	Strength       [2]float32
}

// Envelope is how strong the shake is over time.
type Envelope struct {
	Attack  float32 // seconds up to full strength
	Decay   float32 // seconds down to the sustain level
	Sustain float32 // level held until the end, 1 = full strength
	Release float32 // seconds to fade out after the end
}

// Shake is a whole camera_shake file.
type Shake struct {
	Channels        [6]Channel // turn, tilt, roll, then right, forward, up (ChannelNames)
	Rumble          Rumble
	Unknown84       [2]float32
	Envelope        Envelope
	Falloff         float32 // power of the fade between the inner and the outer radius
	Length          float32 // seconds until the release starts
	TurnToSource    uint8
	Endless         uint8
	DelayByDistance uint8 // starts later further away, at the speed of sound (340 m/s)
	_               uint8
	Unknown_A8      [8]byte
}

// Size is the size of a file.
const Size = 176

// ChannelNames names the channels in order. The engine turns the first one around the up axis,
// the second around the right axis and the third around the view direction.
var ChannelNames = [6]string{"turn (yaw)", "tilt (pitch)", "roll", "right", "forward", "up"}

// Load reads a file.
func Load(main []byte) (*Shake, error) {
	if len(main) < Size {
		return nil, fmt.Errorf("a camera shake has %v bytes, this file %v", Size, len(main))
	}
	var s Shake
	if err := binary.Read(bytes.NewReader(main[:Size]), binary.LittleEndian, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Used tells whether the channel moves at all. A sine without a frequency that starts with
// the shake never leaves zero.
func (c Channel) Used() bool {
	return c.Strength != 0 && (c.Wave == WaveConstant || c.Frequency != 0)
}

// At is the channel's value t seconds after the start, at full strength.
func (c Channel) At(t float32) float32 {
	if c.Wave == WaveConstant {
		return c.Strength
	}
	return c.Strength * float32(math.Sin(2*math.Pi*float64(t)*float64(c.Frequency)))
}

// Level is the strength (0 to 1) t seconds after the start, the way the engine works it out.
func (s *Shake) Level(t float32) float32 {
	e := s.Envelope
	over := t - s.Length // seconds past the end
	if s.Endless != 0 {
		over = -1
	}
	switch {
	case t <= 0 || over >= e.Release:
		return 0
	case t < e.Attack:
		return t / e.Attack
	case t-e.Attack < e.Decay:
		p := (t - e.Attack) / e.Decay
		return 1 - p + e.Sustain*p
	case over > 0:
		return e.Sustain * (1 - over/e.Release)
	}
	return e.Sustain
}

// Duration is the time until the shake is over. An endless shake gets its attack, decay and
// three seconds of the held part.
func (s *Shake) Duration() float32 {
	if s.Endless != 0 {
		return s.Envelope.Attack + s.Envelope.Decay + 3
	}
	return s.Length + s.Envelope.Release
}

// Reach is the largest distance each kind of movement gets from rest: degrees and metres.
func (s *Shake) Reach() (degrees, metres float32) {
	const steps = 2000
	for i := range steps {
		t := s.Duration() * float32(i) / steps
		l := s.Level(t)
		var sq [2]float64
		for c, ch := range s.Channels {
			v := float64(ch.At(t) * l)
			sq[c/3] += v * v
		}
		degrees = max(degrees, float32(math.Sqrt(sq[0])*180/math.Pi))
		metres = max(metres, float32(math.Sqrt(sq[1])))
	}
	return degrees, metres
}

func num(f float32) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", f), "0"), ".")
}

// short rounds to about two digits.
func short(f float32) string {
	switch {
	case f >= 10:
		return fmt.Sprintf("%.0f", f)
	case f >= 0.995:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0")
	}
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", f), "0"), ".")
}

func often(f float32) string {
	if f == 1 {
		return "once a second"
	}
	return num(f) + " times a second"
}

func seconds(f float32) string { return num(f) + " s" }

var channelWords = [6]string{"turns left and right", "tilts up and down", "rolls from side to side",
	"slides left and right", "moves forward and back", "moves up and down"}

// pushWords are for a constant channel with a positive and a negative strength (x right,
// y forward, z up, right-handed).
var pushWords = [6][2]string{{"turns to the left", "turns to the right"}, {"tilts up", "tilts down"},
	{"rolls to the right", "rolls to the left"}, {"is pushed to the right", "is pushed to the left"},
	{"is pushed forward", "is pushed back"}, {"is pushed up", "is pushed down"}}

// Describe says in plain sentences what the shake does.
func (s *Shake) Describe() []string {
	var out []string
	deg, m := s.Reach()
	size := "a tiny"
	switch score := max(deg, m*20); {
	case score == 0:
		size = "no"
	case score >= 12:
		size = "a huge"
	case score >= 4:
		size = "a strong"
	case score >= 1.5:
		size = "a clear"
	case score >= 0.5:
		size = "a light"
	}
	first := fmt.Sprintf("This is %v camera shake", size)
	if deg > 0 || m > 0 {
		var parts []string
		if deg > 0 {
			parts = append(parts, "up to "+short(deg)+" degrees")
		}
		if m > 0 {
			parts = append(parts, "up to "+short(m*100)+" cm")
		}
		first += " (" + strings.Join(parts, " and ") + ")"
	}
	if s.Endless != 0 {
		first += " that goes on until something stops it."
	} else {
		first += fmt.Sprintf(" that is over after %v.", seconds(s.Duration()))
	}
	out = append(out, first)
	for i, c := range s.Channels {
		if !c.Used() {
			continue
		}
		amount := num(max(c.Strength, -c.Strength)*180/math.Pi) + " degrees"
		if amount == "1 degrees" {
			amount = "1 degree"
		}
		if i >= 3 {
			amount = num(max(c.Strength, -c.Strength)*100) + " cm"
		}
		if c.Wave == WaveConstant {
			word := pushWords[i][0]
			if c.Strength < 0 {
				word = pushWords[i][1]
			}
			out = append(out, fmt.Sprintf("The camera %v by %v and holds it.", word, amount))
		} else {
			out = append(out, fmt.Sprintf("The camera %v by %v, %v.", channelWords[i], amount, often(c.Frequency)))
		}
	}
	e := s.Envelope
	life := fmt.Sprintf("It reaches full strength after %v", seconds(e.Attack))
	if e.Attack == 0 {
		life = "It starts at full strength"
	}
	if e.Decay > 0 && e.Sustain != 1 {
		life += fmt.Sprintf(", drops to %.0f%% within %v", e.Sustain*100, seconds(e.Decay))
	}
	switch {
	case s.Endless != 0:
		life += fmt.Sprintf(" and stays there; once stopped it fades out over %v.", seconds(e.Release))
	case e.Release > 0:
		life += fmt.Sprintf(" and fades out over %v from %v on.", seconds(e.Release), seconds(s.Length))
	default:
		life += fmt.Sprintf(" and ends at %v without a fade.", seconds(s.Length))
	}
	out = append(out, life)
	switch f := s.Falloff; {
	case f == 0:
		out = append(out, "It is equally strong everywhere inside its radius.")
	case f == 1:
		out = append(out, "It gets weaker evenly with distance.")
	case f > 1:
		out = append(out, fmt.Sprintf("It gets weaker quickly with distance (power %v).", num(f)))
	default:
		out = append(out, fmt.Sprintf("It stays strong until close to the edge of its radius (power %v).", num(f)))
	}
	if s.TurnToSource != 0 {
		out = append(out, "The movement is turned toward the source of the shake.")
	}
	if s.DelayByDistance != 0 {
		out = append(out, "It arrives later further away, at the speed of sound (340 m/s).")
	}
	if s.Rumble.Mode != 0 {
		out = append(out, "The controller rumbles as well.")
	} else {
		out = append(out, "The controller does not rumble.")
	}
	return out
}
