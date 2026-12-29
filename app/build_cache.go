// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Caches of archived builds (FORK.md 118 and 201). Each build has its own folder,
// <cacheDir>/builds/<label>_<store id>, with two compressed files: the file tables
// (all the versions slider needs) and the per-file metadata (the Browser's search
// filters). A file starts with the key it was made for and is written under another
// name first, so a half-written or outdated one is never used.

import (
	"bufio"
	"encoding/gob"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/xypwn/filediver/buildarchive"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

const (
	buildCacheTablesFile = "tables.gob.zst"
	buildCacheMetaFile   = "metadata.gob.zst"
	buildCacheTmpPrefix  = ".tmp."
	buildCacheFormat     = 1
)

// DefaultBuildCacheLimit is the default of [BuildCacheLimit].
const DefaultBuildCacheLimit = 300 << 20

// minFreeForCache is how much room the drive must have left for caches to be written.
const minFreeForCache = 2 << 30

// BuildCacheLimit is how many bytes the caches of archived builds may take up together;
// the ones not used for longest are removed first. 0 or less: no caches are written.
var BuildCacheLimit atomic.Int64

func init() { BuildCacheLimit.Store(DefaultBuildCacheLimit) }

// buildCacheKey must match for a cache file to be used.
type buildCacheKey struct {
	Format     int
	StructHash uint64
	Build      string // store folder and build label
	IndexSize  int64  // size of the build's index file
}

type buildCacheMeta struct {
	Metadata           map[stingray.FileID]FileMetadata
	SkinOverrideGroups []datalib.UnitSkinOverrideGroup
}

var buildCacheStructHash = sync.OnceValue(func() uint64 {
	return structHash[struct {
		Tables stingray.DataDir
		Meta   buildCacheMeta
	}]()
})

type buildCache struct {
	dir string
	key buildCacheKey
}

func openBuildCache(cacheDir string, b *buildarchive.Build) *buildCache {
	return &buildCache{dir: buildCacheDir(cacheDir, b), key: buildCacheKey{
		Format:     buildCacheFormat,
		StructHash: buildCacheStructHash(),
		Build:      filepath.Clean(b.Store().Dir) + "|" + b.Label(),
		IndexSize:  b.IndexSize(),
	}}
}

// buildCacheDir is the cache folder of an archived build: cacheDir/builds/<label>_<store>.
func buildCacheDir(cacheDir string, b *buildarchive.Build) string {
	h := fnv.New32a()
	h.Write([]byte(filepath.Clean(b.Store().Dir)))
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, b.Label())
	return filepath.Join(cacheDir, "builds", fmt.Sprintf("%s_%08x", name, h.Sum32()))
}

// read decodes a cache file into v and reports whether it is there, whole and current.
func (c *buildCache) read(name string, v any) bool {
	return readZstdGob(filepath.Join(c.dir, name), func(dec *gob.Decoder) error {
		var key buildCacheKey
		if err := dec.Decode(&key); err != nil {
			return err
		}
		if key != c.key {
			return errors.New("cache is out of date")
		}
		return dec.Decode(v)
	}) == nil
}

func (c *buildCache) write(name string, v any) error {
	if BuildCacheLimit.Load() <= 0 {
		return errors.New("build caches are turned off")
	}
	return writeZstdGob(filepath.Join(c.dir, name), c.key, v)
}

// readTables returns the build's file tables (nil if they are not in the cache).
func (c *buildCache) readTables(fsys fs.FS, path string) *stingray.DataDir {
	var dd stingray.DataDir
	if !c.read(buildCacheTablesFile, &dd) || len(dd.Files) == 0 {
		return nil
	}
	dd.FS, dd.Path = fsys, path // the file system is not part of the cache
	return &dd
}

func (c *buildCache) writeTables(dd *stingray.DataDir) error {
	d := *dd
	d.FS = nil
	return c.write(buildCacheTablesFile, d)
}

// used marks the cache as just used; after a write, older caches make room.
func (c *buildCache) used(wrote bool) {
	now := time.Now()
	_ = os.Chtimes(c.dir, now, now)
	if wrote {
		// files of the cache as it was before FORK.md 201
		_ = os.Remove(filepath.Join(c.dir, cacheKeyFilename))
		_ = os.Remove(filepath.Join(c.dir, cacheDataFilename))
		_ = os.Chtimes(c.dir, now, now) // removing changes the folder's time
		pruneBuildCaches(filepath.Dir(c.dir), BuildCacheLimit.Load(), c.dir)
	}
}

// PruneBuildCaches brings the build caches in cacheDir down to [BuildCacheLimit].
func PruneBuildCaches(cacheDir string) {
	pruneBuildCaches(filepath.Join(cacheDir, "builds"), BuildCacheLimit.Load(), "")
}

// pruneBuildCaches removes the build cache folders in dir that were not used for longest
// until the rest take up at most limit bytes. The folder keep stays in any case.
func pruneBuildCaches(dir string, limit int64, keep string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type entry struct {
		path string
		used time.Time
		size int64
	}
	var list []entry
	var total int64
	for _, e := range ents {
		path := filepath.Join(dir, e.Name())
		if !e.IsDir() || !isBuildCacheFolder(path) {
			continue
		}
		if info, err := e.Info(); err == nil {
			size, _ := folderSize(path, nil)
			list = append(list, entry{path, info.ModTime(), size})
			total += size
		}
	}
	slices.SortFunc(list, func(a, b entry) int { return a.used.Compare(b.used) })
	for _, e := range list {
		if total <= limit {
			break
		}
		if e.path != keep {
			_ = os.RemoveAll(e.path)
			total -= e.size
		}
	}
}

// isBuildCacheFolder says whether dir holds only cache files (so removing it removes
// nothing else).
func isBuildCacheFolder(dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) == 0 {
		return false
	}
	for _, e := range ents {
		if !e.Type().IsRegular() || !isBuildCacheFile(e.Name()) {
			return false
		}
	}
	return true
}

func isBuildCacheFile(name string) bool {
	switch name {
	case buildCacheTablesFile, buildCacheMetaFile, cacheKeyFilename, cacheDataFilename:
		return true
	}
	return strings.HasPrefix(name, buildCacheTmpPrefix)
}

// folderSize adds up the files directly in dir whose names pass (nil: all).
func folderSize(dir string, pass func(name string) bool) (size int64, files int) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	for _, e := range ents {
		if !e.Type().IsRegular() || pass != nil && !pass(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil {
			size += info.Size()
			files++
		}
	}
	return size, files
}

// readZstdGob opens a file written by [writeZstdGob] and hands its decoder to read.
func readZstdGob(path string, read func(*gob.Decoder) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := zstd.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return err
	}
	defer zr.Close()
	return read(gob.NewDecoder(bufio.NewReaderSize(zr, 1<<20)))
}

// writeZstdGob writes values, compressed, to path, replacing the file only once it is
// written completely. It refuses when the drive is nearly full.
func writeZstdGob(path string, values ...any) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if free, ok := freeDiskSpace(dir); ok && free < minFreeForCache {
		return fmt.Errorf("not writing %v: less than %v GB left on the drive", filepath.Base(path), minFreeForCache>>30)
	}
	// left over from a run that was stopped while writing
	if old, err := filepath.Glob(filepath.Join(dir, buildCacheTmpPrefix+"*")); err == nil {
		for _, p := range old {
			if info, err := os.Stat(p); err == nil && time.Since(info.ModTime()) > time.Hour {
				_ = os.Remove(p)
			}
		}
	}
	tmp, err := os.CreateTemp(dir, buildCacheTmpPrefix+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		tmp.Close()
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	zw, err := zstd.NewWriter(tmp, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(zw, 1<<20)
	enc := gob.NewEncoder(bw)
	for _, v := range values {
		if err := enc.Encode(v); err != nil {
			zw.Close()
			return err
		}
	}
	if err := errors.Join(bw.Flush(), zw.Close(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
