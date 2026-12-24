// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// hd1index lists the files of a Helldivers 1 install, or writes some of them out.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/xypwn/filediver/stingray"
)

func main() {
	list := flag.String("list", "", "write the file list (tab separated) here")
	typ := flag.String("type", "", "with -out: only files of this type (name or 0x hash)")
	name := flag.String("name", "", "with -out: only this file (name or 0x hash)")
	limit := flag.Int("limit", 0, "with -out: at most this many files (0 = all)")
	out := flag.String("out", "", "write raw files to this folder")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: hd1index [options] <contents folder>")
	}
	dd, err := stingray.OpenDataDir(context.Background(), flag.Arg(0), nil)
	if err != nil {
		log.Fatal(err)
	}
	if !dd.IsHD1 {
		log.Fatal("not a Helldivers 1 contents folder")
	}
	ids := make([]stingray.FileID, 0, len(dd.Files))
	for id := range dd.Files {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, stingray.FileID.Cmp)
	fmt.Println(len(dd.Archives), "bundles,", len(ids), "files")

	if *list != "" {
		f, err := os.Create(*list)
		if err != nil {
			log.Fatal(err)
		}
		w := bufio.NewWriter(f)
		for _, id := range ids {
			info := dd.Files[id][0]
			fmt.Fprintf(w, "%v\t%v\t%v\t%v\t%v\t%v", id.Type, id.Name, info.ArchiveID, len(dd.Files[id]),
				info.Files[stingray.DataMain].Size, info.Files[stingray.DataStream].Size)
			if part, ok := dd.HD1Parts[id]; ok {
				fmt.Fprintf(w, "\t%v\t%x\t%v", part.File, part.Properties, part.Index)
			}
			fmt.Fprintln(w)
		}
		if err := w.Flush(); err != nil {
			log.Fatal(err)
		}
		f.Close()
	}

	if *out == "" {
		return
	}
	var wantType, wantName stingray.Hash
	if *typ != "" {
		if wantType, err = stingray.ParseOrSum(*typ); err != nil {
			log.Fatal(err)
		}
	}
	if *name != "" {
		if wantName, err = stingray.ParseOrSum(*name); err != nil {
			log.Fatal(err)
		}
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	n := 0
	for _, id := range ids {
		if *typ != "" && id.Type != wantType || *name != "" && id.Name != wantName {
			continue
		}
		if *limit > 0 && n >= *limit {
			break
		}
		n++
		for _, part := range []stingray.DataType{stingray.DataMain, stingray.DataStream} {
			b, err := dd.ReadRaw(id, part)
			if err == stingray.ErrFileDataTypeNotExist {
				continue
			} else if err != nil {
				log.Printf("%v.%v: %v", id.Name, id.Type, err)
				continue
			}
			p := filepath.Join(*out, fmt.Sprintf("%016x.%016x.%v", id.Name.Value, id.Type.Value, part))
			if err := os.WriteFile(p, b, 0o644); err != nil {
				log.Fatal(err)
			}
		}
	}
	fmt.Println(n, "files written")
}
