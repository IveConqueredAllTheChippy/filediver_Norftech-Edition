// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// User builds: catalogues of builds newer than the bundled history, read by a user with
// their own table key and saved as "<label>.cat.gz" (stats only, no table, no key). They
// are added on top of the bundled history when it is loaded, so a key owner can follow a
// new game patch without a new filediver release. A later filediver whose bundle already
// holds a build skips the user's copy of it.

// CatalogueFileName is the file a build's catalogue is saved under.
func CatalogueFileName(label string) string {
	r := strings.NewReplacer(" ", "_", "/", "_", "\\", "_", ":", "_", "..", "_")
	return r.Replace(label) + ".cat.gz"
}

// SaveCatalogue writes c as dir/<label>.cat.gz (whole or not at all) and returns the path.
func SaveCatalogue(dir string, c *Catalogue) (string, error) {
	if c == nil || strings.TrimSpace(c.Build) == "" {
		return "", errors.New("catalogue has no build label")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, CatalogueFileName(c.Build))
	tmp := path + ".tmp"
	err := func() error {
		f, err := os.Create(tmp)
		if err != nil {
			return err
		}
		zw := gzip.NewWriter(f)
		if err := WriteCatalogue(zw, c); err != nil {
			f.Close()
			return err
		}
		if err := zw.Close(); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}()
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, os.Rename(tmp, path)
}

// LoadCatalogue reads one saved catalogue.
func LoadCatalogue(path string) (*Catalogue, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", filepath.Base(path), err)
	}
	c, err := ReadCatalogue(zr)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", filepath.Base(path), err)
	}
	return c, nil
}

// AddCatalogues adds the saved catalogues of dir whose builds come after the history's last
// build (in label order, which is date order for archived builds), then relinks names
// across a layout change. It returns the labels added. A missing dir adds nothing.
func (h *History) AddCatalogues(dir string) (added []string, err error) {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.cat.gz"))
	var cats []*Catalogue
	var errs []error
	for _, p := range paths {
		c, err := LoadCatalogue(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		cats = append(cats, c)
	}
	added, err = h.AddNewer(cats)
	if err != nil {
		errs = append(errs, err)
	}
	return added, errors.Join(errs...)
}

// AddNewer adds the catalogues whose builds come after the history's last build, oldest
// first, and relinks when any was added.
func (h *History) AddNewer(cats []*Catalogue) (added []string, err error) {
	last := ""
	if n := len(h.Builds); n > 0 {
		last = h.Builds[n-1]
	}
	slices.SortFunc(cats, func(a, b *Catalogue) int { return strings.Compare(a.Build, b.Build) })
	for _, c := range cats {
		if c.Build <= last || h.Index(c.Build) >= 0 {
			continue
		}
		h.Add(c)
		last = c.Build
		added = append(added, c.Build)
	}
	if len(added) > 0 {
		h.Relink()
		h.idx = nil // Relink renames props
	}
	return added, nil
}
