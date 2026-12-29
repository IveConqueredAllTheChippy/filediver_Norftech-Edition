// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package patch

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"regexp"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestWriteZip(t *testing.T) {
	file := func(name string) File {
		f := File{ID: stingray.NewFileID(stingray.Sum(name), stingray.Sum("particles"))}
		f.Parts[stingray.DataMain] = []byte(name)
		return f
	}
	var b bytes.Buffer
	if err := WriteZip(&b, "mod", "text", []Option{{Name: "a", Files: []File{file("a")}}, {Name: "b", Files: []File{file("b")}}}, "read me"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	data, err := fs.ReadFile(z, "manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != 1 || m.Name != "mod" || len(m.Options) != 2 || !regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`).MatchString(m.Guid) {
		t.Fatalf("%s", data)
	}
	for _, o := range m.Options {
		for _, ext := range []string{"", ".stream", ".gpu_resources"} {
			if _, err := fs.Stat(z, o.Include[0]+"/9ba626afa44a3aa3.patch_0"+ext); err != nil {
				t.Error(err)
			}
		}
	}
}
