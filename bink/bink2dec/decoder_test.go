// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package bink2dec

import (
	"errors"
	"io"
	"os"
	"testing"

	"github.com/xypwn/filediver/bink"
)

func TestRegistered(t *testing.T) {
	if bink.OpenBink2 == nil {
		t.Fatal("bink.OpenBink2 not set")
	}
	if _, err := Open([]byte("KB2n not a real file")); err == nil {
		t.Fatal("garbage opened")
	}
}

// TestRealFile decodes a real video named by BINK2_TEST_FILE (HD2 files are not shipped).
func TestRealFile(t *testing.T) {
	path := os.Getenv("BINK2_TEST_FILE")
	if path == "" {
		t.Skip("set BINK2_TEST_FILE to a .bk2 file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	w, h := dec.Size()
	rgb := make([]byte, w*h*3)
	n := 0
	for {
		err := dec.Next(rgb)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("frame %d: %v", n, err)
		}
		n++
	}
	if n != dec.Frames() {
		t.Fatalf("decoded %d frames, header says %d", n, dec.Frames())
	}
	k, err := dec.Seek(dec.Frames() / 2)
	if err != nil || k > dec.Frames()/2 {
		t.Fatalf("seek: %d %v", k, err)
	}
	if err := dec.Next(rgb); err != nil {
		t.Fatal(err)
	}
	t.Logf("%dx%d, %d frames, seek %d -> keyframe %d", w, h, n, dec.Frames()/2, k)
}
