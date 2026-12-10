// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// entitydata-export writes the plain entity data (app/entitydata: mounts, units and
// visibility masks) of game builds whose entity tables are sealed. It needs the table key
// (FILEDIVER_HD2_KEYFILE) and writes only the extracted components, never the tables or
// the key.
//
//	entitydata-export -out app/entitydata <build dir>...
//	entitydata-export -out app/entitydata -store <archive> <build label>...
//
// Each build dir holds data/game/{generated_entities.dl_bin, dl_library.dl_typelib}; its
// base name is used as the build name. Builds with the same entity data share one file.
// Plain (release) builds are skipped: filediver reads them directly. Existing entries
// of index.json are kept. -with-plain exports plain builds too, for comparing builds.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/cmd/tools/internal/builddata"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/tablekey"
)

func main() {
	out := flag.String("out", "app/entitydata", "output folder")
	withPlain := flag.Bool("with-plain", false, "also export plain (release) builds, e.g. to compare builds")
	store := flag.String("store", "", "game version archive (chunk store): the arguments are then build labels, e.g. 2024-05-14, read from it without unpacking")
	flag.Parse()
	keys, err := tablekey.FromEnvOptional()
	if err != nil {
		fmt.Fprintln(os.Stderr, "key:", err)
		os.Exit(1)
	}
	kind := builddata.Kind[datalib.BuildEntityData]{
		IndexName:  app.EntityDataIndexName,
		FilePrefix: "entities-",
		FileExt:    ".bin.gz",
		Skip: func(dataFS fs.FS) (bool, error) {
			plain, err := app.EntityTableIsPlain(dataFS)
			return plain && !*withPlain, err
		},
		TableSHA256: app.EntityTableSHA256,
		Extract:     func(dataFS fs.FS) (*datalib.BuildEntityData, error) { return app.ExtractBuildEntityData(dataFS, keys) },
		Encode: func(d *datalib.BuildEntityData) ([]byte, error) {
			var buf bytes.Buffer
			err := app.EncodeEntityDataFile(&buf, d)
			return buf.Bytes(), err
		},
		Name: func(d *datalib.BuildEntityData, build string, sums []string) {
			d.Build, d.SealedSHA256 = build, sums
		},
		Summary: func(d *datalib.BuildEntityData) string {
			return fmt.Sprintf("%d mounts, %d units, %d masks", len(d.Mounts), len(d.Units), len(d.Masks))
		},
	}
	if *store != "" {
		var srcs []builddata.Source
		if srcs, err = builddata.StoreSources(*store, flag.Args()); err == nil {
			err = builddata.ExportSources(kind, *out, srcs)
		}
	} else {
		err = builddata.Export(kind, *out, flag.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
