// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"strings"
	"testing"
)

func TestScriptsDistComesFromTheFork(t *testing.T) {
	info, err := scriptsDistAsset().FetchInfo(scriptsDistVersion) // a versioned address needs no network
	if err != nil {
		t.Fatal(err)
	}
	if info.ResolvedVersion != scriptsDistVersion ||
		!strings.HasPrefix(info.DownloadUrl, "https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition/releases/download/"+scriptsDistVersion+"/scripts-dist-") {
		t.Errorf("%+v", info)
	}
}
