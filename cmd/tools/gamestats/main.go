// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// gamestats reads the game's settings tables of archived builds (or a game folder).
//
//	gamestats names   -store DIR -out names.txt         field names from the builds whose typelib has them
//	gamestats dump    -store DIR -build LABEL [-table generated_x.dl_bin] [-names names.txt]
//
// Sealed tables need FILEDIVER_HD2_KEYFILE (see package tablekey); the key is only read.
package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"path/filepath"
	"sync"
	"time"

	"crypto/sha1"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/stingray"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/dltables"
	"github.com/xypwn/filediver/gamestats"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/tablekey"
)

func die(err error) {
	fmt.Fprintln(os.Stderr, "gamestats:", err)
	os.Exit(1)
}

// keys returns the user's table key, or nil when none is set. A key file that is set but
// unreadable is an error.
func keys() *tablekey.Keys {
	k, err := tablekey.FromEnvOptional()
	if err != nil {
		die(err)
	}
	return k
}

func openStore(dir string) *buildarchive.Store {
	s, err := buildarchive.Open(dir, 512<<20)
	if err != nil {
		die(err)
	}
	return s
}

func dataFS(store *buildarchive.Store, game, label string) (fs.FS, string) {
	if game != "" {
		return os.DirFS(game), "game folder"
	}
	b, err := store.Find(label)
	if err != nil {
		die(err)
	}
	f, err := b.DataFS()
	if err != nil {
		die(err)
	}
	return f, b.Label()
}

func loadNames(path string) *dltables.Names {
	if path == "" { // the names bundled with filediver
		ns, err := dltables.EmbeddedNames()
		if err != nil {
			die(err)
		}
		return ns
	}
	f, err := os.Open(path)
	if err != nil {
		die(err)
	}
	defer f.Close()
	ns, err := dltables.ReadNames(f)
	if err != nil {
		die(err)
	}
	return ns
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gamestats names|layout|dump|cat|cats|merge|relink|devpack [flags]")
		os.Exit(2)
	}
	cmd := os.Args[1]
	fl := flag.NewFlagSet(cmd, flag.ExitOnError)
	storeDir := fl.String("store", "", "build archive folder")
	game := fl.String("game", "", "game data folder (instead of -store)")
	build := fl.String("build", "", "build label (dump)")
	table := fl.String("table", "", "table file name (dump; empty = list tables)")
	namesPath := fl.String("names", "", "names file from 'gamestats names'")
	out := fl.String("out", "", "output file")
	workers := fl.Int("workers", 3, "cats: builds read at once")
	budget := fl.Int("budget", 0, "cats: stop after this many seconds (0 = no limit)")
	in := fl.String("in", "", "merge: folder of per-build catalogues")
	report := fl.String("report", "", "relink: write the joined key pairs to this file")
	stringsTSV := fl.String("strings", "", "strings-en.tsv of a developer pack (cat with -game)")
	fl.Parse(os.Args[2:])
	typeNames := dltables.TypeNameList(hashes.DLTypeNames)

	switch cmd {
	case "names":
		s := openStore(*storeDir)
		ns := dltables.NewNames()
		seen := map[[20]byte]bool{}
		for i := len(s.Builds) - 1; i >= 0; i-- {
			b := s.Builds[i]
			f, err := b.DataFS()
			if err != nil {
				continue
			}
			raw, err := tablekey.ReadGameFile(f, "dl_library.dl_typelib", keys())
			if err != nil {
				fmt.Fprintln(os.Stderr, b.Label(), err)
				continue
			}
			sum := sha1.Sum(raw)
			if seen[sum] {
				continue
			}
			seen[sum] = true
			tl, err := dltables.ParseTypelib(raw, nil)
			if err != nil {
				fmt.Fprintln(os.Stderr, b.Label(), err)
				continue
			}
			if tl.HasNames {
				before := len(ns.Types)
				ns.Add(tl, b.Date)
				fmt.Fprintf(os.Stderr, "%s: %d types, %d new\n", b.Label(), len(tl.Types), len(ns.Types)-before)
			}
		}
		w := os.Stdout
		if *out != "" {
			f, err := os.Create(*out)
			if err != nil {
				die(err)
			}
			defer f.Close()
			w = f
		}
		if err := ns.Write(w); err != nil {
			die(err)
		}
	case "layout":
		// Print every type's members (offset, size, name; "" = unnamed) as the names apply to -build.
		var s *buildarchive.Store
		if *game == "" {
			s = openStore(*storeDir)
		}
		f, label := dataFS(s, *game, *build)
		b, err := dltables.OpenBuild(f, keys(), loadNames(*namesPath), typeNames, dltables.Resolver{})
		if err != nil {
			die(err)
		}
		w := bufio.NewWriter(os.Stdout)
		defer w.Flush()
		fmt.Fprintf(w, "# %s\n", label)
		for _, t := range b.TL.Types {
			fmt.Fprintf(w, "T\t%08x\t%s\t%d\n", t.Hash, t.Name, t.Size)
			for i := range t.Members {
				m := &t.Members[i]
				fmt.Fprintf(w, "M\t%d\t%d\t%s\t%08x\n", m.Offset, m.Size, m.Name, m.TypeID)
			}
		}
	case "dump":
		var s *buildarchive.Store
		if *game == "" {
			s = openStore(*storeDir)
		}
		f, label := dataFS(s, *game, *build)
		b, err := dltables.OpenBuild(f, keys(), loadNames(*namesPath), typeNames, dltables.Resolver{})
		if err != nil {
			die(err)
		}
		w := bufio.NewWriter(os.Stdout)
		defer w.Flush()
		fmt.Fprintf(w, "# %s: typelib %d types, names: exact %d carried %d unnamed %d\n", label, len(b.TL.Types), b.Exact, b.Carried, b.Unnamed)
		if *table == "" {
			for _, t := range b.Tables() {
				ins, err := b.Instances(t)
				fmt.Fprintf(w, "%s\t%d instances\t%v\n", t, len(ins), err)
			}
			return
		}
		nodes, err := b.Decode(*table)
		for _, n := range nodes {
			dltables.WriteTree(w, n, 0)
		}
		if err != nil {
			die(err)
		}
	case "cat":
		var s *buildarchive.Store
		if *game == "" {
			s = openStore(*storeDir)
		}
		f, label := dataFS(s, *game, *build)
		h64, h32 := hashNames()
		res := dltables.Resolver{Hash64: func(h uint64) string { return h64[h] }, Hash32: func(h uint32) string { return h32[h] }}
		ns := loadNames(*namesPath)
		b, err := dltables.OpenBuild(f, keys(), ns, typeNames, res)
		if err != nil {
			die(err)
		}
		var lm map[uint32]string
		if *stringsTSV != "" {
			lm = loadStringsTSV(*stringsTSV)
		} else if s != nil {
			dd, _, err := app.OpenArchivedDataDir(context.Background(), *storeDir, label, nil)
			if err != nil {
				die(err)
			}
			lm = stingray_strings.LoadLanguageMap(dd, stingray.Sum("us").Thin())
		}
		c, err := gamestats.Read(b, label, func(id uint32) string { return lm[id] }, func(h uint64) string { return h64[h] })
		if err != nil {
			die(err)
		}
		w := bufio.NewWriter(os.Stdout)
		defer w.Flush()
		for _, it := range c.Items {
			fmt.Fprintf(w, "== %s / %s / %s  [%s]\n", it.Group, it.Sub, it.Name, it.Key)
			sec := ""
			for _, p := range it.Props {
				if p.Section != sec {
					sec = p.Section
					fmt.Fprintf(w, "   -- %s\n", sec)
				}
				g := ""
				if p.Guessed {
					g = "?"
				}
				fmt.Fprintf(w, "      %s%s = %s\n", p.Label, g, p.Value)
			}
		}
	case "cats":
		// One catalogue per archived build into -out (a folder); skips builds already done;
		// stops after -budget seconds so it can be run again to continue.
		s := openStore(*storeDir)
		ns := loadNames(*namesPath)
		h64, h32 := hashNames()
		res := dltables.Resolver{Hash64: func(h uint64) string { return h64[h] }, Hash32: func(h uint32) string { return h32[h] }}
		os.MkdirAll(*out, 0o755)
		start := time.Now()
		// Text ids are hashes of the string keys, so they stay the same across builds: one
		// English map from the newest and the oldest build (union) names every build.
		var lm map[uint32]string
		loadLM := func() {
			if lm != nil {
				return
			}
			cache := filepath.Join(*out, "..", "strings-en-cache.tsv")
			if m := loadStringsTSV(cache); len(m) > 0 {
				lm = m
				return
			}
			lm = map[uint32]string{}
			defer func() {
				if fo, err := os.Create(cache); err == nil {
					bw := bufio.NewWriter(fo)
					for id, t := range lm {
						fmt.Fprintf(bw, "%d\t%s\n", id, strings.NewReplacer("\t", " ", "\n", " ", "\r", "").Replace(t))
					}
					bw.Flush()
					fo.Close()
				}
			}()
			for _, bd := range []*buildarchive.Build{s.Builds[len(s.Builds)-1], s.Builds[0]} {
				dd, _, err := app.OpenArchivedDataDir(context.Background(), *storeDir, bd.Label(), nil)
				if err != nil {
					fmt.Fprintln(os.Stderr, bd.Label(), err)
					continue
				}
				for id, t := range stingray_strings.LoadLanguageMap(dd, stingray.Sum("us").Thin()) {
					if _, ok := lm[id]; !ok {
						lm[id] = t
					}
				}
			}
			fmt.Fprintf(os.Stderr, "%d English strings (%v)\n", len(lm), time.Since(start).Round(time.Second))
		}
		loadLM()
		var wg sync.WaitGroup
		sem := make(chan struct{}, *workers)
		for _, bd := range s.Builds {
			if *budget > 0 && time.Since(start) > time.Duration(*budget)*time.Second {
				fmt.Fprintln(os.Stderr, "budget used up; run again to continue")
				break
			}
			name := filepath.Join(*out, strings.ReplaceAll(bd.Label(), " ", "_")+".cat.gz")
			if _, err := os.Stat(name); err == nil {
				continue
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(bd *buildarchive.Build) {
				defer func() { <-sem; wg.Done() }()
				t0 := time.Now()
				f, err := bd.DataFS()
				if err != nil {
					fmt.Fprintln(os.Stderr, bd.Label(), err)
					return
				}
				b, err := dltables.OpenBuild(f, keys(), ns, typeNames, res)
				if err != nil {
					fmt.Fprintln(os.Stderr, bd.Label(), err)
					return
				}
				c, err := gamestats.Read(b, bd.Label(), func(id uint32) string { return lm[id] }, func(h uint64) string { return h64[h] })
				if err != nil {
					fmt.Fprintln(os.Stderr, bd.Label(), err)
					return
				}
				tmp := name + ".tmp"
				fo, err := os.Create(tmp)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					return
				}
				zw := gzip.NewWriter(fo)
				gamestats.WriteCatalogue(zw, c)
				zw.Close()
				fo.Close()
				os.Rename(tmp, name)
				fmt.Fprintf(os.Stderr, "%s: %d items, names exact %d carried %d unnamed %d, %v\n", bd.Label(), len(c.Items), b.Exact, b.Carried, b.Unnamed, time.Since(t0).Round(time.Second))
			}(bd)
		}
		wg.Wait()
	case "merge":
		// Merge the per-build catalogues of -in (oldest first, by the store's order when -store
		// is given, else by file name) into one history file -out (gzip).
		var files []string
		if *storeDir != "" {
			for _, bd := range openStore(*storeDir).Builds {
				files = append(files, filepath.Join(*in, strings.ReplaceAll(bd.Label(), " ", "_")+".cat.gz"))
			}
		} else {
			files, _ = filepath.Glob(filepath.Join(*in, "*.cat.gz"))
		}
		h := gamestats.NewHistory()
		for _, fn := range files {
			fi, err := os.Open(fn)
			if err != nil {
				continue
			}
			zr, err := gzip.NewReader(fi)
			if err != nil {
				die(err)
			}
			c, err := gamestats.ReadCatalogue(zr)
			fi.Close()
			if err != nil {
				die(err)
			}
			h.Add(c)
		}
		rs := h.Relink()
		fmt.Fprintf(os.Stderr, "relinked %d stats across layout changes (%d got their name back)\n", rs.Linked, rs.Renamed)
		if *report != "" {
			os.WriteFile(*report, []byte(strings.Join(rs.Links, "\n")+"\n"), 0o644)
		}
		fo, err := os.Create(*out)
		if err != nil {
			die(err)
		}
		zw, _ := gzip.NewWriterLevel(fo, gzip.BestCompression)
		if err := h.Write(zw); err != nil {
			die(err)
		}
		zw.Close()
		fo.Close()
		fmt.Fprintf(os.Stderr, "%d builds, %d items, %d props\n", len(h.Builds), len(h.Items), len(h.Props))
	case "relink":
		// Join stats across layout changes in an existing history (-in file, -out file); merge
		// already does this.
		fi, err := os.Open(*in)
		if err != nil {
			die(err)
		}
		zr, err := gzip.NewReader(fi)
		if err != nil {
			die(err)
		}
		h, err := gamestats.ReadHistory(zr)
		fi.Close()
		if err != nil {
			die(err)
		}
		before := len(h.Props)
		rs := h.Relink()
		fo, err := os.Create(*out)
		if err != nil {
			die(err)
		}
		zw, _ := gzip.NewWriterLevel(fo, gzip.BestCompression)
		if err := h.Write(zw); err != nil {
			die(err)
		}
		zw.Close()
		fo.Close()
		fmt.Fprintf(os.Stderr, "relinked %d stats (%d got their name back), %d -> %d props\n", rs.Linked, rs.Renamed, before, len(h.Props))
		if *report != "" {
			os.WriteFile(*report, []byte(strings.Join(rs.Links, "\n")+"\n"), 0o644)
		}
	case "devpack":
		// Developer pack of an UNSEALED build only: its plaintext tables and English strings.
		s := openStore(*storeDir)
		f, label := dataFS(s, "", *build)
		if *out == "" {
			die(fmt.Errorf("-out is needed"))
		}
		os.MkdirAll(filepath.Join(*out, "game"), 0o755)
		ents, err := fs.ReadDir(f, "game")
		if err != nil {
			die(err)
		}
		for _, e := range ents {
			raw, err := fs.ReadFile(f, "game/"+e.Name())
			if err != nil || !tablekey.LooksPlain(raw) {
				fmt.Fprintln(os.Stderr, "skipped (sealed or unreadable):", e.Name())
				continue
			}
			os.WriteFile(filepath.Join(*out, "game", e.Name()), raw, 0o644)
		}
		dd, _, err := app.OpenArchivedDataDir(context.Background(), *storeDir, label, nil)
		if err != nil {
			die(err)
		}
		lm := stingray_strings.LoadLanguageMap(dd, stingray.Sum("us").Thin())
		sf, err := os.Create(filepath.Join(*out, "strings-en.tsv"))
		if err != nil {
			die(err)
		}
		bw := bufio.NewWriter(sf)
		for id, t := range lm {
			fmt.Fprintf(bw, "%d\t%s\n", id, strings.NewReplacer("\t", " ", "\n", "\\n", "\r", "").Replace(t))
		}
		bw.Flush()
		sf.Close()
		fmt.Fprintln(os.Stderr, label, len(lm), "strings")
	default:
		die(fmt.Errorf("unknown command %q", cmd))
	}
}
