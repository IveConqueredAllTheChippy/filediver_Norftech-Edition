// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// kitdata-export writes the plain kit data (app/kitdata) of game builds whose armour
// tables are sealed. It needs the table key (FILEDIVER_HD2_KEYFILE) and writes only the
// extracted ids and values, never the tables or the key.
//
//	kitdata-export -out app/kitdata <build dir>...
//	kitdata-export -out app/kitdata -store <archive> <build label>...
//
// Each build dir holds data/game/{generated_customization_armor_sets.dl_bin,
// generated_customization_passive_bonuses.dl_bin, dl_library.dl_typelib}; its base name
// is used as the build name. Builds with the same kit data share one file. Existing
// entries of index.json are kept.
package main

import (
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
	out := flag.String("out", "app/kitdata", "output folder")
	store := flag.String("store", "", "game version archive (chunk store): the arguments are then build labels, e.g. 2024-05-14, read from it without unpacking")
	flag.Parse()
	keys, err := tablekey.FromEnvOptional()
	if err != nil {
		fmt.Fprintln(os.Stderr, "key:", err)
		os.Exit(1)
	}
	kind := builddata.Kind[datalib.KitData]{
		IndexName:   app.KitDataIndexName,
		FilePrefix:  "kits-",
		FileExt:     ".json.gz",
		TableSHA256: app.SealedTableSHA256,
		Extract:     func(dataFS fs.FS) (*datalib.KitData, error) { return app.ExtractBuildKitData(dataFS, keys) },
		Encode:      app.EncodeKitData,
		Name: func(d *datalib.KitData, build string, sums []string) {
			d.Build, d.SealedSHA256 = build, sums
		},
		Summary: func(d *datalib.KitData) string {
			return fmt.Sprintf("%d kits, %d passives", len(d.Kits), len(d.Passives))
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
