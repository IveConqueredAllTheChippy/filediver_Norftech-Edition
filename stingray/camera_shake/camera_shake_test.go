// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package camera_shake

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture() []byte {
	b := make([]byte, Size)
	f := func(o int, v float32) { binary.LittleEndian.PutUint32(b[o:], math.Float32bits(v)) }
	f(0, math.Pi/180) // turn, 1 degree, 2 per second
	f(4, 2)
	f(0x30, -0.1) // pushed back 10 cm
	b[0x38] = 3
	f(0x8c, 0.1)
	f(0x90, 0.2)
	f(0x94, 0.5)
	f(0x98, 0.4)
	f(0x9c, 2)
	f(0xa0, 1)
	b[0xa6] = 1
	return b
}

func TestShake(t *testing.T) {
	s, err := Load(fixture())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]float32{{0, 0}, {0.05, 0.5}, {0.2, 0.75}, {0.9, 0.5}, {1.2, 0.25}, {1.4, 0}, {5, 0}} {
		if l := s.Level(c[0]); math.Abs(float64(l-c[1])) > 1e-4 {
			t.Errorf("level at %v: %v, want %v", c[0], l, c[1])
		}
	}
	if s.Duration() != 1.4 {
		t.Error("duration", s.Duration())
	}
	text := strings.Join(s.Describe(), "\n")
	for _, w := range []string{"turns left and right by 1 degree, 2 times a second", "is pushed back by 10 cm", "drops to 50%", "speed of sound", "does not rumble", "over after 1.4 s"} {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in:\n%v", w, text)
		}
	}
	if _, err := Load(make([]byte, 20)); err == nil {
		t.Error("a short file was accepted")
	}
}

// TestGameFiles reads every file of CAMERA_SHAKE_TEST_DIR (own files, never in the repository).
func TestGameFiles(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(os.Getenv("CAMERA_SHAKE_TEST_DIR"), "*"))
	if os.Getenv("CAMERA_SHAKE_TEST_DIR") == "" {
		t.Skip("CAMERA_SHAKE_TEST_DIR not set")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Load(b)
		if err != nil {
			t.Fatal(f, err)
		}
		deg, m := s.Reach()
		if !(deg >= 0 && deg < 1000 && m >= 0 && m < 100) || !(s.Duration() > 0 && s.Duration() < 3600) {
			t.Error(f, deg, m, s.Duration())
		}
		t.Logf("%v\n%v", filepath.Base(f), strings.Join(s.Describe(), "\n"))
	}
	t.Log(len(files), "files")
}
