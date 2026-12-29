// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package timpani

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestPCM(t *testing.T) {
	const samples = 100
	var main bytes.Buffer
	put := func(v any) {
		if err := binary.Write(&main, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	hdrSize := uint32(binary.Size(soundHeader{}))
	put([2]uint32{1, 0})
	put(entry{Name: stingray.Hash{Value: 7}, Offset: 32, Size: hdrSize + 4*samples})
	put(soundHeader{HeaderSize: hdrSize, DataSize: 4 * samples, NumSamples: samples, Format: 1, NumChannels: 2, SampleRate: 48000, BitsPerSample: 16})
	for i := range samples {
		put([2]int16{int16(i), -16384})
	}

	sounds, err := LoadBank(main.Bytes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sounds) != 1 || sounds[0].Name.Value != 7 || sounds[0].Ext() != ".wav" {
		t.Fatalf("got %+v", sounds)
	}
	res := decodeAll(t, &sounds[0])
	if len(res) != 2*samples || res[1] != -0.5 || res[2*99] != 99./32768 {
		t.Errorf("wrong samples: %v", res)
	}
	var out bytes.Buffer
	if _, err := sounds[0].WriteTo(&out); err != nil || out.Len() != 44+4*samples {
		t.Errorf("wav file is %v bytes, error %v", out.Len(), err)
	}

	for n := range main.Len() {
		if _, err := LoadBank(main.Bytes()[:n], nil); err == nil {
			t.Fatalf("no error for a bank cut off after %v bytes", n)
		}
	}
}

// TestFiles reads the banks extracted to the folder in TIMPANI_BANKS (<name>.main, <name>.stream).
func TestFiles(t *testing.T) {
	dir := os.Getenv("TIMPANI_BANKS")
	if dir == "" {
		t.Skip("TIMPANI_BANKS not set")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.main"))
	if err != nil || len(files) == 0 {
		t.Fatal("no banks", err)
	}
	for _, f := range files {
		main, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		stream, err := os.ReadFile(strings.TrimSuffix(f, ".main") + ".stream")
		if err != nil {
			t.Fatal(err)
		}
		sounds, err := LoadBank(main, stream)
		if err != nil {
			t.Fatal(err)
		}
		for i := range sounds {
			n := len(decodeAll(t, &sounds[i]))
			t.Logf("%v %v: %v samples", sounds[i].Name, sounds[i].Ext(), n)
		}
	}
}

func decodeAll(t *testing.T, s *Sound) (res []float32) {
	dec, err := s.NewDecoder()
	if err != nil {
		t.Fatal(s.Name, err)
	}
	for {
		b, err := dec.Decode()
		if err == io.EOF {
			return res
		} else if err != nil {
			t.Fatal(s.Name, err)
		}
		res = append(res, b...)
	}
}
