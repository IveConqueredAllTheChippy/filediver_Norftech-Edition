// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package modkit

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

const (
	maxFiles    = 50_000
	maxUnpacked = 24 << 30
	maxSmall    = 64 << 20 // pictures and texts
)

var (
	keepDoc   = regexp.MustCompile(`(?i)(\.(txt|md|rtf|pdf|json)$|licen[sc]e|credit|readme)`)
	keepImage = regexp.MustCompile(`(?i)\.(png|jpe?g|webp|gif)$`)
	isProgram = regexp.MustCompile(`(?i)\.(dll|exe|asi|bat|cmd|ps1|vbs|js|msi|scr|lnk|dl_bin|ini|lua|com|pif|reg|hta|jar|py)$`)
	isPacked  = regexp.MustCompile(`(?i)\.(zip|7z|rar)$`)
	badPart   = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)
)

// file is one file of a mod, wherever it is.
type file struct {
	name string // cleaned path, with /
	size int64
	open func() (io.ReadCloser, error)
	zip  *zip.File // set for files in a zip

	mu   sync.Mutex
	disk string // where it is on disk, once it is
	tmp  string // where it goes when it has to be unpacked
}

// path unpacks the file if need be and returns where it is.
func (f *file) path() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.disk != "" {
		return f.disk, nil
	}
	r, err := f.open()
	if err != nil {
		return "", fmt.Errorf("%s can't be unpacked: %w", f.name, err)
	}
	defer r.Close()
	if err := writeNew(f.tmp, r, f.size); err != nil {
		return "", fmt.Errorf("%s can't be unpacked: %w", f.name, err)
	}
	f.disk = f.tmp
	return f.disk, nil
}

// writeNew writes exactly size bytes of r to a new file.
func writeNew(to string, r io.Reader, size int64) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	w, err := os.Create(to)
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(r, size+1))
	if err == nil && n != size {
		err = errors.New("its size is not what the mod says")
	}
	if err = errors.Join(err, w.Close()); err != nil {
		os.Remove(to)
	}
	return err
}

const tmpPrefix = "norftech-mod-"

// sweep deletes what a program that was cut off left behind long ago.
func sweep(dir string) {
	if dir == "" {
		dir = os.TempDir()
	}
	old, _ := filepath.Glob(filepath.Join(dir, tmpPrefix+"*"))
	for _, d := range old {
		if st, err := os.Lstat(d); err == nil && st.IsDir() && time.Since(st.ModTime()) > 14*24*time.Hour {
			os.RemoveAll(d)
		}
	}
}

// cleanPath makes a path from inside a packed file safe. ok is false for
// paths that would leave the folder.
func cleanPath(p string) (string, bool) {
	p = strings.ReplaceAll(p, `\`, "/")
	if strings.HasPrefix(p, "/") || strings.ContainsAny(p, ":\x00") {
		return "", false
	}
	p = path.Clean(p)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	parts := strings.Split(p, "/")
	for i, s := range parts {
		s = strings.TrimRight(s, ". ") // Windows drops them
		s = strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune(`<>"|?*`, r) {
				return '_'
			}
			return r
		}, s)
		if s == "" || badPart.MatchString(s) {
			s = "_" + s
		}
		parts[i] = s
	}
	return strings.Join(parts, "/"), true
}

// shelf collects the files of a mod.
type shelf struct {
	files   []*file
	seen    map[string]bool
	left    []string // programs and the like, never taken along
	packed  []string // packed files inside
	total   int64
	tmp     string
	closers []io.Closer
}

func (s *shelf) close() error {
	var err error
	for _, c := range s.closers {
		err = errors.Join(err, c.Close())
	}
	s.closers = nil
	if s.tmp != "" {
		err = errors.Join(err, os.RemoveAll(s.tmp))
	}
	return err
}

// add sorts one file in; nil when it isn't taken.
func (s *shelf) add(name string, size int64) (*file, error) {
	p, ok := cleanPath(name)
	if !ok {
		return nil, fmt.Errorf("this mod holds a file with an unsafe path (%q), so it was not opened", name)
	}
	base := path.Base(p)
	_, _, _, isPatch := parsePatchName(base)
	switch {
	case isPatch:
	case isProgram.MatchString(base):
		s.left = append(s.left, p)
		return nil, nil
	case isPacked.MatchString(base):
		s.packed = append(s.packed, p)
		return nil, nil
	case !keepDoc.MatchString(base) && !keepImage.MatchString(base):
		return nil, nil
	case size > maxSmall:
		return nil, nil
	}
	if low := strings.ToLower(p); s.seen[low] {
		return nil, fmt.Errorf("this mod holds the file %q twice, so it is not clear which one counts", p)
	} else {
		s.seen[low] = true
	}
	if s.total += size; size < 0 || len(s.files) >= maxFiles || s.total > maxUnpacked {
		return nil, errors.New("this is too big to be a mod")
	}
	f := &file{name: p, size: size, tmp: filepath.Join(s.tmp, filepath.FromSlash(p))}
	s.files = append(s.files, f)
	return f, nil
}

// gather finds the files of a mod: a folder, a .zip, .7z or .rar, or one
// patch file with its two companions.
func gather(src, tmpDir string, say Progress) (_ *shelf, err error) {
	st, err := os.Stat(src)
	if err != nil {
		return nil, fmt.Errorf("there is no file or folder at %s", src)
	}
	s := &shelf{seen: map[string]bool{}}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	onDisk := func(name, full string, size int64) error {
		f, err := s.add(name, size)
		if f != nil {
			f.disk, f.open = full, func() (io.ReadCloser, error) { return os.Open(full) }
		}
		return err
	}
	if st.IsDir() {
		return s, filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			r, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}
			i, err := d.Info()
			if err != nil {
				return err
			}
			return onDisk(filepath.ToSlash(r), p, i.Size())
		})
	}
	if a, n, _, ok := parsePatchName(filepath.Base(src)); ok {
		// Any of the three may be picked. Their names may differ in case.
		ents, err := os.ReadDir(filepath.Dir(src))
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			if a2, n2, _, ok := parsePatchName(e.Name()); ok && a2 == a && n2 == n && e.Type().IsRegular() {
				i, err := e.Info()
				if err != nil {
					return nil, err
				}
				if err := onDisk(e.Name(), filepath.Join(filepath.Dir(src), e.Name()), i.Size()); err != nil {
					return nil, err
				}
			}
		}
		return s, nil
	}
	head := make([]byte, 8)
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	n, _ := io.ReadFull(f, head)
	f.Close()
	head = head[:n]
	sweep(tmpDir)
	if s.tmp, err = os.MkdirTemp(tmpDir, tmpPrefix); err != nil {
		return nil, err
	}
	cant := func(kind string, err error) error {
		if errors.Is(err, zip.ErrAlgorithm) {
			return fmt.Errorf("this %s is packed in a way this program can't read. Unpack it and open the folder instead", kind)
		}
		return fmt.Errorf("this %s can't be read, maybe the download was cut off: %w", kind, err)
	}
	// 7z and rar can only be read well from front to back, so they are
	// unpacked at once. Files of a zip are unpacked when they are needed.
	now := func(kind string, f *file, r io.Reader) error {
		if err := writeNew(f.tmp, r, f.size); err != nil {
			return cant(kind, err)
		}
		f.disk = f.tmp
		f.open = func() (io.ReadCloser, error) { return os.Open(f.disk) }
		return nil
	}
	switch {
	case strings.HasPrefix(string(head), "PK"):
		z, err := zip.OpenReader(src)
		if err != nil {
			return nil, cant("zip", err)
		}
		s.closers = append(s.closers, z)
		for _, e := range z.File {
			if !e.Mode().IsRegular() || strings.HasSuffix(e.Name, "/") || strings.HasSuffix(e.Name, `\`) {
				continue
			}
			if e.Flags&1 != 0 {
				return nil, errors.New("this zip has a password. Unpack it and open the folder instead")
			}
			f, err := s.add(e.Name, int64(e.UncompressedSize64))
			if err != nil {
				return nil, err
			}
			if f != nil {
				if e.Method != zip.Store && e.Method != zip.Deflate {
					return nil, cant("zip", zip.ErrAlgorithm)
				}
				f.open, f.zip = e.Open, e
			}
		}
	case strings.HasPrefix(string(head), "7z\xbc\xaf\x27\x1c"):
		z, err := sevenzip.OpenReader(src)
		if err != nil {
			return nil, cant("7z file", err)
		}
		defer z.Close()
		for i, e := range z.File {
			say.say("Unpacking", i, len(z.File))
			if !e.Mode().IsRegular() {
				continue
			}
			f, err := s.add(e.Name, int64(e.UncompressedSize))
			if err != nil {
				return nil, err
			}
			if f == nil {
				continue
			}
			r, err := e.Open()
			if err != nil {
				return nil, cant("7z file", err)
			}
			err = now("7z file", f, r)
			r.Close()
			if err != nil {
				return nil, err
			}
		}
	case strings.HasPrefix(string(head), "Rar!"):
		z, err := rardecode.OpenReader(src)
		if err != nil {
			return nil, cant("rar file", err)
		}
		defer z.Close()
		for i := 0; ; i++ {
			h, err := z.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, cant("rar file", err)
			}
			say.say("Unpacking", i, 0)
			if h.IsDir || !h.Mode().IsRegular() {
				continue
			}
			f, err := s.add(h.Name, h.UnPackedSize)
			if err != nil {
				return nil, err
			}
			if f != nil {
				if err := now("rar file", f, z); err != nil {
					return nil, err
				}
			}
		}
	default:
		return nil, errors.New("choose a mod: a .zip, .7z or .rar file, a folder, or a file with .patch_ in its name")
	}
	slices.SortFunc(s.files, func(a, b *file) int { return strings.Compare(a.name, b.name) })
	return s, nil
}
