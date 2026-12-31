// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package modkit

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

// testdata/sample-mod.zip is made up: two options, the second with a red and
// a blue choice, and files that hold a few words.

func fid(n, t string) stingray.FileID { return stingray.NewFileID(stingray.Sum(n), stingray.Sum(t)) }

func open(t *testing.T, p string) *Mod {
	t.Helper()
	m, err := Open(p, OpenOptions{Temp: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	return m
}

func check(t *testing.T, m *Mod) {
	t.Helper()
	read := func(v *View, id stingray.FileID) string {
		b, err := v.ReadPart(id, stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	body, skin, hat := fid("body", "unit"), fid("skin", "texture"), fid("hat", "unit")
	if v := m.View(m.Default()); read(v, skin) != "main red" || read(v, body) != "main b" {
		t.Error("the first choices are not what is shown first")
	}
	v := m.View([]Pick{{On: true}, {On: true, Choice: 1}})
	if read(v, skin) != "main blue" || read(v, body) != "main own" || read(v, hat) != "main h" {
		t.Error("the second choice does not win over the base")
	}
	if n := len(m.View([]Pick{{}, {}}).IDs()); n != 0 {
		t.Errorf("%d files with everything off", n)
	}
}

func TestZip(t *testing.T) {
	m := open(t, "testdata/sample-mod.zip")
	if m.Name != "Nice Armour" || m.Who() != "Jane" || !strings.HasSuffix(m.Page(), "/mods/77") {
		t.Errorf("%q %q %q", m.Name, m.Who(), m.Page())
	}
	check(t, m)
}

func TestFolder(t *testing.T) {
	dir := t.TempDir()
	z, err := zip.OpenReader("testdata/sample-mod.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		p := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err != nil || os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, b, 0o644) != nil {
			t.Fatal("can't unpack the sample")
		}
	}
	check(t, open(t, dir))
}

func TestNotAMod(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.zip")
	if err := os.WriteFile(p, []byte("PK\x03\x04 nonsense"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m, err := Open(p, OpenOptions{Temp: t.TempDir()}); err == nil {
		m.Close()
		t.Error("nonsense was opened as a mod")
	}
}
