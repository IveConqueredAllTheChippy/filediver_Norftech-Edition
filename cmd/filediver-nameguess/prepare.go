// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Preparing a job: reads the build's file tables (a game folder or a build in a game
// version archive, the same way Filediver opens them) and writes the job's data folder.
// Only file tables and the settings tables in data/game are read; nothing is written
// outside the job folder.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/nameguess"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/tablekey"
)

type prepared struct {
	Files, Archives, Unnamed int
	Tables, SealedTables     int
	TableStrings             int
	TablesNote               string
}

// openData opens the game data of a job: an archived build, a game folder or its data folder.
func openData(ctx context.Context, gameDir, build string, logf func(string, ...any)) (*stingray.DataDir, string, error) {
	if buildarchive.IsStore(gameDir) {
		logf("reading build %q from the game version archive %s", build, gameDir)
		dd, b, err := app.OpenArchivedDataDir(ctx, gameDir, build, nil)
		if err != nil {
			return nil, "", err
		}
		return dd, b.Label(), nil
	}
	dataPath := filepath.Join(gameDir, "data")
	if _, err := os.Stat(filepath.Join(gameDir, "data")); err != nil {
		dataPath = gameDir // the data folder itself
	}
	logf("reading the file tables of %s", dataPath)
	dd, err := stingray.OpenDataDir(ctx, dataPath, nil)
	if err != nil {
		return nil, "", err
	}
	return dd, filepath.Base(filepath.Clean(gameDir)), nil
}

func looksPlainTable(b []byte) bool {
	if bytes.HasPrefix(b, []byte("LTLD")) {
		return true
	}
	i := bytes.Index(b, []byte("LDLD"))
	return i >= 0 && i < 64
}

// tableStrings returns the text strings in the build's settings tables (data/game). Sealed
// tables are opened with the key file when there is one; the key is never written anywhere.
func tableStrings(dd *stingray.DataDir, keyFile string, st *prepared, logf func(string, ...any)) []string {
	if dd.FS == nil {
		return nil
	}
	ents, err := fs.ReadDir(dd.FS, "game")
	if err != nil {
		st.TablesNote = "no data/game folder"
		return nil
	}
	var keys *tablekey.Keys
	if keyFile != "" {
		keys, err = tablekey.Load(keyFile)
		if err != nil {
			logf("table key file: %v (sealed tables are skipped)", err)
			keys = nil
		}
	}
	seen := map[string]bool{}
	var out []string
	sealedSkipped := 0
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !(strings.HasSuffix(n, ".dl_bin") || strings.Contains(n, "typelib")) {
			continue
		}
		b, err := fs.ReadFile(dd.FS, "game/"+n)
		if err != nil {
			continue
		}
		if !looksPlainTable(b) {
			st.SealedTables++
			if keys == nil {
				sealedSkipped++
				continue
			}
			p, ok := keys.Open(b)
			if !ok {
				sealedSkipped++
				continue
			}
			b = p
		}
		st.Tables++
		for _, s := range asciiRuns(b, 4) {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	if sealedSkipped > 0 {
		st.TablesNote = fmt.Sprintf("%d sealed tables skipped (no table key file, or it did not open them)", sealedSkipped)
	}
	sort.Strings(out)
	return out
}

// asciiRuns returns runs of name characters (lower case) of at least n bytes.
func asciiRuns(b []byte, n int) []string {
	var out []string
	start := -1
	for i := 0; i <= len(b); i++ {
		ok := false
		if i < len(b) {
			c := b[i]
			ok = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '/' || c == '.' || c == '-'
		}
		if ok {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= n && i-start <= 200 {
			out = append(out, strings.ToLower(string(b[start:i])))
		}
		start = -1
	}
	return out
}

// prepare writes data/ of a job folder: known-names.txt, files-by-archive.txt, table-strings.txt.
func prepare(ctx context.Context, jobDir string, j *nameguess.Job, logf func(string, ...any)) (*prepared, error) {
	dd, label, err := openData(ctx, j.GameDir, j.Build, logf)
	if err != nil {
		return nil, err
	}
	if j.Label == "" {
		j.Label = label
	}
	dataDir := filepath.Join(jobDir, "data")
	if err := os.MkdirAll(dataDir, 0777); err != nil {
		return nil, err
	}
	st := &prepared{}

	// Known names: Filediver's list plus everything earlier jobs found.
	known := map[uint64]string{}
	for _, s := range hashes.ParseHashes(hashes.Hashes) {
		known[murmur([]byte(s))] = s
	}
	for _, s := range nameguess.FoundNames(filepath.Dir(jobDir)) {
		known[murmur([]byte(s))] = s
	}
	if err := writeLines(filepath.Join(dataDir, "known-names.txt"), "# Filediver's names (hashes/hashes.txt, BSD licence) and names found by earlier jobs", func(w func(string)) {
		names := make([]string, 0, len(known))
		for _, s := range known {
			names = append(names, s)
		}
		sort.Strings(names)
		for _, s := range names {
			w(s)
		}
	}); err != nil {
		return nil, err
	}

	// Files by archive.
	arcs := make([]stingray.Hash, 0, len(dd.Archives))
	for a := range dd.Archives {
		arcs = append(arcs, a)
	}
	sort.Slice(arcs, func(i, k int) bool { return arcs[i].Value < arcs[k].Value })
	unnamed := map[uint64]bool{}
	if err := writeLines(filepath.Join(dataDir, "files-by-archive.txt"), "# A <archive hash>, then <file name hash> <type hash> of each file in it", func(w func(string)) {
		for _, a := range arcs {
			w(fmt.Sprintf("A %016x", a.Value))
			ids := dd.Archives[a]
			sort.Slice(ids, func(i, k int) bool { return ids[i].Name.Value < ids[k].Name.Value })
			for _, id := range ids {
				w(fmt.Sprintf("%016x %016x", id.Name.Value, id.Type.Value))
				if _, ok := known[id.Name.Value]; !ok {
					unnamed[id.Name.Value] = true
				}
			}
		}
	}); err != nil {
		return nil, err
	}
	st.Files, st.Archives, st.Unnamed = len(dd.Files), len(dd.Archives), len(unnamed)

	ts := tableStrings(dd, j.KeyFile, st, logf)
	st.TableStrings = len(ts)
	if err := writeLines(filepath.Join(dataDir, "table-strings.txt"), "# Text found in the build's settings tables (data/game)", func(w func(string)) {
		for _, s := range ts {
			w(s)
		}
	}); err != nil {
		return nil, err
	}
	logf("prepared %s: %d files in %d archives, %d unnamed file names; %d settings tables read (%d sealed), %d text strings in them. %s",
		j.Label, st.Files, st.Archives, st.Unnamed, st.Tables, st.SealedTables, st.TableStrings, st.TablesNote)
	b, _ := json.MarshalIndent(st, "", "  ")
	return st, os.WriteFile(filepath.Join(dataDir, "prepared.json"), b, 0666)
}

func writeLines(path, header string, fill func(w func(string))) error {
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 1<<20)
	bw.WriteString(header + "\n")
	fill(func(s string) { bw.WriteString(s); bw.WriteByte('\n') })
	if err := bw.Flush(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
