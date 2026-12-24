// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package steampath

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/andygrunwald/vdf"
)

// FindApp looks for a game's folder in every Steam library it can find (FORK.md 127).
// Unlike GetAppPath it does not need Steam's list of the apps in each library, which
// Steam does not update right after an install: it looks at the folders themselves.
// valid tells whether a folder holds the game. extraLibraries are "common" folders to
// look in as well. The error lists the folders that were tried.
func FindApp(appID, dirName string, valid func(dir string) error, extraLibraries ...string) (string, error) {
	return findApp(steamRoots(), appID, dirName, valid, extraLibraries)
}

func findApp(roots []string, appID, dirName string, valid func(dir string) error, extraLibraries []string) (string, error) {
	var tried []string
	seen := make(map[string]bool)
	try := func(dir string) bool {
		dir = filepath.Clean(dir)
		if key := strings.ToLower(dir); seen[key] {
			return false
		} else {
			seen[key] = true
		}
		err := valid(dir)
		if err != nil {
			tried = append(tried, dir)
		}
		return err == nil
	}

	for _, common := range extraLibraries {
		if dir := filepath.Join(common, dirName); try(dir) {
			return dir, nil
		}
	}
	for _, library := range libraries(roots) {
		apps := filepath.Join(library, "steamapps")
		if name := manifestInstallDir(filepath.Join(apps, "appmanifest_"+appID+".acf")); name != "" {
			if dir := filepath.Join(apps, "common", name); try(dir) {
				return dir, nil
			}
		}
		if dir := filepath.Join(apps, "common", dirName); try(dir) {
			return dir, nil
		}
	}
	if len(tried) == 0 {
		return "", fmt.Errorf("no Steam library found")
	}
	return "", fmt.Errorf("not in %v", strings.Join(tried, ", "))
}

// libraries returns the roots and the library folders their lists name.
func libraries(roots []string) []string {
	var res []string
	seen := make(map[string]bool)
	add := func(dir string) {
		if dir == "" {
			return
		}
		dir = filepath.Clean(dir)
		if key := strings.ToLower(dir); !seen[key] {
			seen[key] = true
			res = append(res, dir)
		}
	}
	for _, root := range roots {
		add(root)
		for _, sub := range []string{"steamapps", "config"} {
			m := readVDF(filepath.Join(root, sub, "libraryfolders.vdf"))
			for key, v := range child(m, "libraryfolders") {
				switch v := v.(type) {
				case map[string]any:
					path, _ := v["path"].(string)
					add(path)
				case string: // lists of before 2021: number and path
					if strings.Trim(key, "0123456789") == "" {
						add(v)
					}
				}
			}
		}
	}
	return res
}

func manifestInstallDir(path string) string {
	dir, _ := child(readVDF(path), "AppState")["installdir"].(string)
	if dir != filepath.Base(dir) {
		return ""
	}
	return dir
}

func child(m map[string]any, name string) map[string]any {
	for k, v := range m {
		if strings.EqualFold(k, name) {
			res, _ := v.(map[string]any)
			return res
		}
	}
	return nil
}

// readVDF returns nil if the file can't be read.
func readVDF(path string) map[string]any {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	m, err := vdf.NewParser(f).Parse()
	if err != nil {
		return nil
	}
	return m
}
