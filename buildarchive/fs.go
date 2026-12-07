// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package buildarchive

import (
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"
)

// DataFS returns the build's "data" directory as a read-only file system,
// ready for [stingray.OpenDataDirFS]. Files are read from the chunk store
// on demand; nothing is written to disk.
func (b *Build) DataFS() (fs.FS, error) {
	return b.SubFS("data")
}

// SubFS returns the build directory dir (slash separated, relative to the
// build root, "." for the root itself) as a read-only file system.
func (b *Build) SubFS(dir string) (fs.FS, error) {
	if err := b.load(); err != nil {
		return nil, err
	}
	dir = strings.ToLower(path.Clean(dir))
	if _, ok := b.dirs[dir]; !ok {
		return nil, &fs.PathError{Op: "sub", Path: dir, Err: fs.ErrNotExist}
	}
	return &buildFS{b: b, root: dir}, nil
}

// buildFS implements fs.FS, fs.StatFS and fs.ReadDirFS.
type buildFS struct {
	b    *Build
	root string // lower-case, "." for the build root
}

var (
	_ fs.StatFS    = (*buildFS)(nil)
	_ fs.ReadDirFS = (*buildFS)(nil)
)

// full maps a name inside the FS to the lower-case name inside the build.
func (f *buildFS) full(op, name string) (string, error) {
	if !fs.ValidPath(name) {
		return "", &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	name = strings.ToLower(name)
	if f.root == "." {
		return name, nil
	}
	if name == "." {
		return f.root, nil
	}
	return f.root + "/" + name, nil
}

func (f *buildFS) Open(name string) (fs.File, error) {
	full, err := f.full("open", name)
	if err != nil {
		return nil, err
	}
	if fe, ok := f.b.files[full]; ok {
		return &file{fe: fe, cache: f.b.store.chunks, name: path.Base(name)}, nil
	}
	if children, ok := f.b.dirs[full]; ok {
		return &dir{fsys: f, full: full, name: path.Base(name), children: children}, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

func (f *buildFS) Stat(name string) (fs.FileInfo, error) {
	full, err := f.full("stat", name)
	if err != nil {
		return nil, err
	}
	if fe, ok := f.b.files[full]; ok {
		return fileInfo{name: path.Base(name), size: fe.Size}, nil
	}
	if _, ok := f.b.dirs[full]; ok {
		return fileInfo{name: path.Base(name), dir: true}, nil
	}
	return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
}

func (f *buildFS) ReadDir(name string) ([]fs.DirEntry, error) {
	full, err := f.full("readdir", name)
	if err != nil {
		return nil, err
	}
	children, ok := f.b.dirs[full]
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	return f.entries(children), nil
}

func (f *buildFS) entries(children []string) []fs.DirEntry {
	out := make([]fs.DirEntry, 0, len(children))
	for _, c := range children {
		if fe, ok := f.b.files[c]; ok {
			out = append(out, fs.FileInfoToDirEntry(fileInfo{name: path.Base(c), size: fe.Size}))
		} else {
			out = append(out, fs.FileInfoToDirEntry(fileInfo{name: path.Base(c), dir: true}))
		}
	}
	return out
}

type fileInfo struct {
	name string
	size int64
	dir  bool
}

func (fi fileInfo) Name() string       { return fi.name }
func (fi fileInfo) Size() int64        { return fi.size }
func (fi fileInfo) ModTime() time.Time { return time.Time{} }
func (fi fileInfo) IsDir() bool        { return fi.dir }
func (fi fileInfo) Sys() any           { return nil }
func (fi fileInfo) Mode() fs.FileMode {
	if fi.dir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}

// file is an open file of a build. It implements io.ReadSeeker and io.ReaderAt.
type file struct {
	fe     *fileEntry
	cache  *chunkCache
	name   string
	pos    int64
	closed bool
}

func (f *file) Stat() (fs.FileInfo, error) { return fileInfo{name: f.name, size: f.fe.Size}, nil }

func (f *file) Close() error {
	if f.closed {
		return fs.ErrClosed
	}
	f.closed = true
	return nil
}

func (f *file) Read(p []byte) (int, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	n, err := f.ReadAt(p, f.pos)
	f.pos += int64(n)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}

func (f *file) Seek(offset int64, whence int) (int64, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += f.pos
	case io.SeekEnd:
		offset += f.fe.Size
	default:
		return 0, errors.New("buildarchive: invalid whence")
	}
	if offset < 0 {
		return 0, errors.New("buildarchive: negative position")
	}
	f.pos = offset
	return offset, nil
}

// ReadAt reads len(p) bytes from off, loading only the chunks that cover them.
func (f *file) ReadAt(p []byte, off int64) (int, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	if off < 0 {
		return 0, errors.New("buildarchive: negative offset")
	}
	chunks := f.fe.Chunks
	// first chunk that ends after off
	i := sort.Search(len(chunks), func(i int) bool { return chunks[i].Offset+chunks[i].Length > off })
	n := 0
	for n < len(p) && i < len(chunks) {
		c := chunks[i]
		data, err := f.cache.get(c.SHA)
		if err != nil {
			return n, err
		}
		if int64(len(data)) != c.Length {
			return n, errors.New("buildarchive: chunk " + c.SHA + " has the wrong length")
		}
		n += copy(p[n:], data[off+int64(n)-c.Offset:])
		i++
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// dir is an open directory of a build.
type dir struct {
	fsys     *buildFS
	full     string
	name     string
	children []string
	pos      int
}

func (d *dir) Stat() (fs.FileInfo, error) { return fileInfo{name: d.name, dir: true}, nil }
func (d *dir) Close() error               { return nil }
func (d *dir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: errors.New("is a directory")}
}

func (d *dir) ReadDir(count int) ([]fs.DirEntry, error) {
	rest := d.children[d.pos:]
	if count > 0 {
		if len(rest) == 0 {
			return nil, io.EOF
		}
		rest = rest[:min(count, len(rest))]
	}
	d.pos += len(rest)
	return d.fsys.entries(rest), nil
}

// RangeID identifies the bytes in [off, off+size) of the build file name
// (slash separated, relative to the build root) without reading them: it
// is a SHA-1 over where the range starts in its first chunk, its size and
// the names of the chunks holding it. Ranges with equal IDs, in any builds
// of the store, hold equal bytes. (Equal bytes can still have different IDs
// when they sit at a different place relative to the chunk borders.)
func (b *Build) RangeID(name string, off, size int64) ([sha1.Size]byte, error) {
	if err := b.load(); err != nil {
		return [sha1.Size]byte{}, err
	}
	fe, ok := b.files[strings.ToLower(path.Clean(name))]
	if !ok {
		return [sha1.Size]byte{}, &fs.PathError{Op: "rangeid", Path: name, Err: fs.ErrNotExist}
	}
	if off < 0 || size < 0 || off+size > fe.Size {
		return [sha1.Size]byte{}, fmt.Errorf("buildarchive: range %v+%v is outside %v (%v bytes)", off, size, name, fe.Size)
	}
	h := sha1.New()
	var num [8]byte
	writeNum := func(x int64) {
		binary.LittleEndian.PutUint64(num[:], uint64(x))
		h.Write(num[:])
	}
	writeNum(size)
	chunks := fe.Chunks
	i := sort.Search(len(chunks), func(i int) bool { return chunks[i].Offset+chunks[i].Length > off })
	if i < len(chunks) {
		writeNum(off - chunks[i].Offset)
	}
	for ; i < len(chunks) && chunks[i].Offset < off+size; i++ {
		h.Write([]byte(chunks[i].SHA))
	}
	var id [sha1.Size]byte
	h.Sum(id[:0])
	return id, nil
}
