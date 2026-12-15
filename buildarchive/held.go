// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package buildarchive

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// IsLean reports whether BuildArchiver wrote the build as a lean download
// (its index, but only the chunks some files need): state.json lists it
// under "lean" until a full archive run completes it.
func (b *Build) IsLean() bool {
	raw, err := os.ReadFile(filepath.Join(b.store.Dir, "state.json"))
	if err != nil {
		return false
	}
	var st struct {
		Lean []string `json:"lean"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return false
	}
	base := filepath.Base(b.indexPath)
	for _, key := range st.Lean {
		// BuildArchiver's PlannedBuild.IndexFileNameFor
		if strings.NewReplacer("|", "_", ":", "-", " ", "_").Replace(key)+".json.gz" == base {
			return true
		}
	}
	return false
}

// StoredChunks lists the chunks the store holds (meant for lean stores,
// which hold few; a full archive holds millions).
func (s *Store) StoredChunks() (map[string]bool, error) {
	dir := filepath.Join(s.Dir, "chunks")
	subs, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, sub := range subs {
		if !sub.IsDir() || len(sub.Name()) != 2 {
			continue
		}
		ents, err := os.ReadDir(filepath.Join(dir, sub.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			n := e.Name()
			if sha, ok := strings.CutSuffix(n, ".z"); ok && len(sha) == 40 {
				have[strings.ToLower(sha)] = true
			} else if sha, ok := strings.CutSuffix(n, ".raw"); ok && len(sha) == 40 {
				have[strings.ToLower(sha)] = true
			}
		}
	}
	return have, nil
}

// Holds reports whether every chunk holding bytes [off, off+size) of the
// build file name (slash separated, relative to the build root, e.g.
// "data/9ba626afa44a3aa3") is in have (see [Store.StoredChunks]).
func (b *Build) Holds(have map[string]bool, name string, off, size int64) bool {
	if b.load() != nil {
		return false
	}
	fe, ok := b.files[strings.ToLower(path.Clean(name))]
	if !ok || off < 0 || off+size > fe.Size {
		return false
	}
	chunks := fe.Chunks
	i := sort.Search(len(chunks), func(i int) bool { return chunks[i].Offset+chunks[i].Length > off })
	for ; i < len(chunks) && chunks[i].Offset < off+size; i++ {
		if !have[strings.ToLower(chunks[i].SHA)] {
			return false
		}
	}
	return true
}
