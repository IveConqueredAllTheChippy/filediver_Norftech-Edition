// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/stingray"
)

// chunkCacheBytes keeps the memory use low enough for a small virtual machine.
const chunkCacheBytes = 48 << 20

// openSource opens a game folder, a data folder or a build of a version archive. For an
// archive, cache (optional) keeps the table of contents between runs.
func openSource(dir, build, cache string) (*stingray.DataDir, string, error) {
	if !buildarchive.IsStore(dir) {
		return app.OpenDataSource(context.Background(), dir, build)
	}
	s, err := buildarchive.Open(dir, chunkCacheBytes)
	if err != nil {
		return nil, "", err
	}
	b, err := s.Find(build)
	if err != nil {
		return nil, "", err
	}
	fsys, err := b.DataFS()
	if err != nil {
		return nil, "", err
	}
	if cache != "" {
		if f, err := os.Open(cache); err == nil {
			defer f.Close()
			dd := &stingray.DataDir{}
			if err := gob.NewDecoder(bufio.NewReader(f)).Decode(dd); err != nil {
				return nil, "", fmt.Errorf("reading %v: %w", cache, err)
			}
			if dd.Path != b.Label() {
				return nil, "", fmt.Errorf("%v is for build %v", cache, dd.Path)
			}
			dd.FS = fsys
			return dd, b.Label(), nil
		}
	}
	dd, err := stingray.OpenDataDirFS(context.Background(), fsys, b.Label(), nil)
	if err != nil {
		return nil, "", err
	}
	if cache != "" {
		f, err := os.Create(cache)
		if err != nil {
			return nil, "", err
		}
		dd.FS = nil
		w := bufio.NewWriter(f)
		err = gob.NewEncoder(w).Encode(dd)
		dd.FS = fsys
		if err == nil {
			err = w.Flush()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, "", fmt.Errorf("writing %v: %w", cache, err)
		}
	}
	return dd, b.Label(), nil
}

// looseArchive is the archive name every full game folder has, so Filediver takes a folder
// with only this one for a game folder of the unpacked edition.
const looseArchive = "9ba626afa44a3aa3"

// writeLoose writes the files as one archive in dir/data.
func writeLoose(dd *stingray.DataDir, ids []stingray.FileID, dir, archive string) error {
	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(filepath.Join(data, "game"), 0o777); err != nil {
		return err
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id stingray.FileID) bool { return len(dd.Files[id]) == 0 })
	slices.SortFunc(ids, func(a, b stingray.FileID) int {
		return cmp.Or(a.Type.Cmp(b.Type), a.Name.Cmp(b.Name))
	})
	ids = slices.Compact(ids)
	ar := stingray.Archive{}
	ar.Header.MagicNum = [4]byte{0x11, 0x00, 0x00, 0xf0}
	for i, id := range ids {
		if len(ar.Types) == 0 || ar.Types[len(ar.Types)-1].Name != id.Type {
			ar.Types = append(ar.Types, stingray.TypeData{Name: id.Type, MainAlignment: 16, GPUAlignment: 64})
		}
		ar.Types[len(ar.Types)-1].Count++
		ar.Files = append(ar.Files, stingray.FileData{ID: id, MainAlignment: 16, GPUAlignment: 64, Index: uint32(i)})
	}
	ar.Header.NumTypes, ar.Header.NumFiles = uint32(len(ar.Types)), uint32(len(ar.Files))
	var off [stingray.NumDataType]uint64
	off[stingray.DataMain] = uint64(binary.Size(ar.Header) + binary.Size(ar.Types) + binary.Size(ar.Files))
	var out [stingray.NumDataType]*os.File
	for t := range stingray.NumDataType {
		f, err := os.Create(filepath.Join(data, archive+t.ArchiveFileExtension()))
		if err != nil {
			return err
		}
		defer f.Close()
		out[t] = f
	}
	// Read in the order the files lie in the build, so each chunk is unpacked once.
	order := make([]int, len(ids))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		x, y := dd.Files[ids[a]][0], dd.Files[ids[b]][0]
		return cmp.Or(x.ArchiveID.Cmp(y.ArchiveID), cmp.Compare(x.Files[0].Offset, y.Files[0].Offset))
	})
	for n, i := range order {
		for t := range stingray.NumDataType {
			if !dd.Files[ids[i]][0].Exists(t) {
				continue
			}
			b, err := dd.Read(ids[i], t)
			if err != nil {
				return fmt.Errorf("%v %v: %w", ids[i], t, err)
			}
			align := uint64(64)
			off[t] = (off[t] + align - 1) / align * align
			if _, err := out[t].WriteAt(b, int64(off[t])); err != nil {
				return err
			}
			ar.Files[i].Offsets[t], ar.Files[i].Sizes[t] = off[t], uint32(len(b))
			off[t] += uint64(len(b))
		}
		if n%200 == 0 {
			fmt.Fprintf(os.Stderr, "%d/%d\n", n, len(order))
		}
	}
	if _, err := out[stingray.DataMain].Seek(0, io.SeekStart); err != nil {
		return err
	}
	for _, part := range []any{ar.Header, ar.Types, ar.Files} {
		if err := binary.Write(out[stingray.DataMain], binary.LittleEndian, part); err != nil {
			return err
		}
	}
	return nil
}
