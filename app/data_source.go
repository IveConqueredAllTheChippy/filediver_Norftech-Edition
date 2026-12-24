// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"context"
	"os"
	"path/filepath"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/stingray"
)

// OpenDataSource opens the file tables of a build, wherever they are: src is a game version
// archive (build names the archived build, "" for the newest), a game folder (its data
// folder is read) or a data folder itself. The label is the archived build's label, or the
// folder's name.
func OpenDataSource(ctx context.Context, src, build string) (dd *stingray.DataDir, label string, err error) {
	if buildarchive.IsStore(src) {
		dd, b, err := OpenArchivedDataDir(ctx, src, build, nil)
		if err != nil {
			return nil, "", err
		}
		return dd, b.Label(), nil
	}
	dd, err = stingray.OpenDataDir(ctx, DataSourceFolder(src), nil)
	if err != nil {
		return nil, "", err
	}
	return dd, filepath.Base(filepath.Clean(src)), nil
}

// DataSourceFolder is the data folder OpenDataSource reads for a game folder or a data folder
// (not for a version archive): src/data (src/contents for the first Helldivers game) when
// there is one, else src.
func DataSourceFolder(src string) string {
	if dir := filepath.Join(src, gameDataFolderName(src)); isDir(dir) {
		return dir
	}
	return src
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
