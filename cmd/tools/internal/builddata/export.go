// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package builddata is the shared loop of the kitdata-export and entitydata-export tools:
// extract plain data from each build folder, group builds whose data is the same, write
// one file per group and keep the index (sealed table SHA-256 -> file name) up to date.
package builddata

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/xypwn/filediver/buildarchive"
)

// Kind describes one sort of build data.
type Kind[T any] struct {
	IndexName  string // index file in the output folder
	FilePrefix string // data file name: FilePrefix + first build name + FileExt
	FileExt    string
	// Skip, if set, tells whether a build folder is left out (err is reported, the build skipped).
	Skip func(dataFS fs.FS) (bool, error)
	// TableSHA256 is the SHA-256 of the sealed table that identifies the build.
	TableSHA256 func(dataFS fs.FS) (string, error)
	Extract     func(dataFS fs.FS) (*T, error)
	// Encode writes the data file contents. It must give the same bytes for the same data.
	Encode func(d *T) ([]byte, error)
	// Name stores the builds' name ("first .. last") and table sums in d before it is written.
	Name func(d *T, build string, sums []string)
	// Summary is printed after a build's data is extracted.
	Summary func(d *T) string
}

// Export extracts the data of each build folder in dirs (base name = build name, holding
// data/game/...), writes the files into out and merges their entries into its index.
// Builds that fail are reported on stderr and left out.
func Export[T any](k Kind[T], out string, dirs []string) error {
	dirs = append([]string(nil), dirs...)
	sort.Strings(dirs)
	var srcs []Source
	for _, dir := range dirs {
		srcs = append(srcs, Source{Name: filepath.Base(filepath.Clean(dir)), FS: os.DirFS(filepath.Join(dir, "data"))})
	}
	return ExportSources(k, out, srcs)
}

// ExportArgs is what the export commands do with their arguments: with a game version
// archive (store) they are build labels read from it, else build folders (see Export).
func ExportArgs[T any](k Kind[T], out, store string, args []string) error {
	if store == "" {
		return Export(k, out, args)
	}
	srcs, err := StoreSources(store, args)
	if err != nil {
		return err
	}
	return ExportSources(k, out, srcs)
}

// Source is one build to export: its name and its data folder.
type Source struct {
	Name string
	FS   fs.FS
}

// StoreSources opens builds of a game version archive (labels or unique starts of them,
// e.g. 2024-05-14) as sources, read straight from the chunk store.
func StoreSources(storeDir string, builds []string) ([]Source, error) {
	s, err := buildarchive.Open(storeDir, 0)
	if err != nil {
		return nil, err
	}
	var out []Source
	for _, want := range builds {
		b, err := s.Find(want)
		if err != nil {
			return nil, err
		}
		fsys, err := b.DataFS()
		if err != nil {
			return nil, err
		}
		out = append(out, Source{Name: b.Label(), FS: fsys})
	}
	return out, nil
}

// ExportSources is Export for sources that are not build folders (see StoreSources).
func ExportSources[T any](k Kind[T], out string, srcs []Source) error {
	idxPath := filepath.Join(out, k.IndexName)
	idx := map[string]string{}
	if b, err := os.ReadFile(idxPath); err == nil {
		if err := json.Unmarshal(b, &idx); err != nil {
			return err
		}
	}
	type group struct {
		data   *T
		builds []string
		sums   []string
	}
	groups := map[[32]byte]*group{}
	var order [][32]byte
	for _, src := range srcs {
		build, dataFS := src.Name, src.FS
		if k.Skip != nil {
			if skip, err := k.Skip(dataFS); err != nil || skip {
				if err != nil {
					fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
				}
				continue
			}
		}
		sum, err := k.TableSHA256(dataFS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
			continue
		}
		d, err := k.Extract(dataFS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
			continue
		}
		b, err := k.Encode(d)
		if err != nil {
			return err
		}
		key := sha256.Sum256(b)
		g, ok := groups[key]
		if !ok {
			g = &group{data: d}
			groups[key] = g
			order = append(order, key)
		}
		g.builds = append(g.builds, build)
		g.sums = append(g.sums, sum)
		fmt.Printf("%v: %v\n", build, k.Summary(d))
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for _, key := range order {
		g := groups[key]
		name := g.builds[0]
		if len(g.builds) > 1 {
			name += " .. " + g.builds[len(g.builds)-1]
		}
		k.Name(g.data, name, g.sums)
		file := k.FilePrefix + g.builds[0] + k.FileExt
		b, err := k.Encode(g.data)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, file), b, 0o644); err != nil {
			return err
		}
		for _, s := range g.sums {
			idx[s] = file
		}
		fmt.Printf("%v: %v (%d builds, %d bytes)\n", file, name, len(g.builds), len(b))
	}
	b, _ := json.MarshalIndent(idx, "", "\t")
	return os.WriteFile(idxPath, append(b, '\n'), 0o644)
}
