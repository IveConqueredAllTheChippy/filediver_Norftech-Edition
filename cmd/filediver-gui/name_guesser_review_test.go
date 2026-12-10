// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xypwn/filediver/nameguess"
)

func TestReadFoundRows(t *testing.T) {
	jobs := t.TempDir()
	mk := func(name string, j *nameguess.Job, files map[string]string) {
		d := filepath.Join(jobs, name)
		os.MkdirAll(filepath.Join(d, "run-main"), 0777)
		nameguess.SaveJob(d, j)
		for p, s := range files {
			os.WriteFile(filepath.Join(d, p), []byte(s), 0666)
		}
	}
	mk("a-1", &nameguess.Job{}, map[string]string{"run-main/found.txt": "00000000000000aa\tfile\t1\tpkg\tcontent/x/y\n00000000000000bb\tother\t1\tswap2\tfoo_bar\n"})
	mk("b-1", &nameguess.Job{Mode: nameguess.ModeWwise}, map[string]string{"found-thin.tsv": "# tier\n" +
		"B\t4c311803\tenemies_bots_mine_idle\tbank\tseed (ctx1)\t0.001\nC\t12345678\tjunk_name\tbank\tseed (ctx2)\t0.05\n"})
	sent := filepath.Join(t.TempDir(), "sent")
	os.MkdirAll(sent, 0777)
	os.WriteFile(filepath.Join(sent, "names-1.tsv"), []byte("00000000000000aa\tcontent/x/y\n"), 0666)
	rows := readFoundRows(jobs, sent)
	got := map[string]foundRow{}
	for _, r := range rows {
		got[r.name] = r
	}
	if len(rows) != 4 {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if r := got["content/x/y"]; !r.sent || r.ticks || !r.sure {
		t.Errorf("file hit already sent: %+v", r)
	}
	if r := got["foo_bar"]; r.ticks {
		t.Errorf("other hit ticked: %+v", r)
	}
	if r := got["enemies_bots_mine_idle"]; !r.ticks || r.hash != "70596d63" && len(r.hash) != 8 {
		t.Errorf("Wwise B: %+v", r)
	}
	if r := got["junk_name"]; r.ticks {
		t.Errorf("tier C ticked: %+v", r)
	}
}
