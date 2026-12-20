// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// gamestats reads the game's settings tables of archived builds (or a game folder).
//
//	gamestats names   -store DIR -out names.txt         field names from the builds whose typelib has them
//	gamestats dump    -store DIR -build LABEL [-table generated_x.dl_bin] [-names names.txt]
//	gamestats cat     -store DIR -build LABEL | -game DIR [-label LABEL] [-save x.cat.gz]   one build's stats
//	gamestats notes   [-from LABEL] [-to LABEL] [-each] [-out notes.md|notes.html]   patch notes from the history
//
// Sealed tables need FILEDIVER_HD2_KEYFILE (see package tablekey); the key is only read.
package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"crypto/sha1"
	"flag"
	"fmt"
	"io"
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
		return os.DirFS(app.DataSourceFolder(game)), "game folder"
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
		fmt.Fprintln(os.Stderr, "usage: gamestats names|layout|dump|cat|cats|merge|add|notes|devpack [flags]")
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
	in := fl.String("in", "", "merge: folder of per-build catalogues (<build>.cat.gz, as cats writes them to its -out)")
	report := fl.String("report", "", "merge: write the stats joined across layout changes to this file")
	from := fl.String("from", "", "notes: older build label (default: the one before -to)")
	to := fl.String("to", "", "notes: newer build label (default: the newest)")
	each := fl.Bool("each", false, "notes: one section per patch between -from and -to")
	newStats := fl.Bool("newstats", false, "notes: also list stats an item did not have before")
	unnamed := fl.Bool("unnamed", false, "notes: include stats whose field names are unknown")
	stringsTSV := fl.String("strings", "", "strings-en.tsv of a developer pack (cat with -game)")
	label := fl.String("label", "", "cat: build label for -game (default \"game folder\"); sorts by it, so start it with the date")
	linkIDs := fl.String("linkids", "", "merge: comma-separated builds whose renamed stratagems join the next build's history (by stratagem id)")
	resolve := fl.Bool("resolve", false, "merge: name the hashes the catalogues were read without, with today's name list")
	save := fl.String("save", "", "cat: also save the catalogue to this .cat.gz (for merge or add)")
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
			w = f
		}
		if err := ns.Write(w); err != nil {
			die(err)
		}
		if w != os.Stdout {
			if err := w.Close(); err != nil {
				die(err)
			}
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
		f, srcLabel := dataFS(s, *game, *build)
		lbl := srcLabel
		if *label != "" {
			lbl = *label
		}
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
			dd, _, err := app.OpenArchivedDataDir(context.Background(), *storeDir, srcLabel, nil)
			if err != nil {
				die(err)
			}
			lm = stingray_strings.LoadLanguageMap(dd, stingray.Sum("us").Thin())
		} else {
			// a game or data folder: its own English strings
			dd, err := stingray.OpenDataDir(context.Background(), app.DataSourceFolder(*game), nil)
			if err != nil {
				die(err)
			}
			lm = stingray_strings.LoadLanguageMap(dd, stingray.Sum("us").Thin())
		}
		c, err := gamestats.Read(b, lbl, func(id uint32) string { return lm[id] }, func(h uint64) string { return h64[h] })
		if err != nil {
			die(err)
		}
		if *save != "" {
			if err := writeGzip(*save, gzip.DefaultCompression, func(w io.Writer) error { return gamestats.WriteCatalogue(w, c) }); err != nil {
				die(err)
			}
			fmt.Fprintf(os.Stderr, "%s: %d items saved to %s\n", lbl, len(c.Items), *save)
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
				if gamestats.IsID(&p) && p.Comment != "" {
					g += "  (" + p.Comment + ")"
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
		if err := os.MkdirAll(*out, 0o755); err != nil {
			die(err)
		}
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
				// a cache only: written whole or not at all, a failure is reported, not fatal
				err := func() error {
					fo, err := os.Create(cache + ".tmp")
					if err != nil {
						return err
					}
					bw := bufio.NewWriter(fo)
					for id, t := range lm {
						fmt.Fprintf(bw, "%d\t%s\n", id, strings.NewReplacer("\t", " ", "\n", " ", "\r", "").Replace(t))
					}
					if err := bw.Flush(); err != nil {
						fo.Close()
						return err
					}
					if err := fo.Close(); err != nil {
						return err
					}
					return os.Rename(cache+".tmp", cache)
				}()
				if err != nil {
					os.Remove(cache + ".tmp")
					fmt.Fprintln(os.Stderr, "strings cache:", err)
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
				err = writeGzip(tmp, gzip.DefaultCompression, func(w io.Writer) error { return gamestats.WriteCatalogue(w, c) })
				if err == nil {
					err = os.Rename(tmp, name)
				}
				if err != nil {
					os.Remove(tmp)
					fmt.Fprintln(os.Stderr, bd.Label(), err)
					return
				}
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
		var cats []*gamestats.Catalogue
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
			cats = append(cats, c)
		}
		// -linkids: these builds' stratagems take the next build's keys where only the name
		// changed (matched by stratagem id), so they share one history
		link := map[string]bool{}
		for _, l := range strings.Split(*linkIDs, ",") {
			if l = strings.TrimSpace(l); l != "" {
				link[l] = true
			}
		}
		for i := len(cats) - 2; i >= 0; i-- {
			if !link[cats[i].Build] {
				continue
			}
			if n := gamestats.LinkStratagemsByID(cats[i], cats[i+1]); n > 0 {
				fmt.Fprintf(os.Stderr, "%s: %d stratagems linked to %s by id\n", cats[i].Build, n, cats[i+1].Build)
			}
		}
		if *resolve {
			h64, _ := hashNames()
			n := 0
			for _, c := range cats {
				n += gamestats.ResolveHashes(c, func(h uint64) string { return h64[h] })
			}
			fmt.Fprintf(os.Stderr, "%d hashes named with the current name list\n", n)
		}
		h := gamestats.NewHistory()
		for _, c := range cats {
			h.Add(c)
		}
		rs := h.Relink()
		fmt.Fprintf(os.Stderr, "relinked %d stats across layout changes (%d got their name back)\n", rs.Linked, rs.Renamed)
		if *report != "" {
			if err := os.WriteFile(*report, []byte(strings.Join(rs.Links, "\n")+"\n"), 0o644); err != nil {
				die(err)
			}
		}
		if err := writeGzip(*out, gzip.BestCompression, h.Write); err != nil {
			die(err)
		}
		fmt.Fprintf(os.Stderr, "%d builds, %d items, %d props\n", len(h.Builds), len(h.Items), len(h.Props))
	case "add":
		// Add per-build catalogues (the .cat.gz files Filediver's "Add to my stats history"
		// saves, or cat's output) newer than the history's last build: -in history.tsv.gz
		// (default: the bundled one) -out new history, catalogue files as arguments.
		var h *gamestats.History
		var err error
		if *in == "" {
			h, err = gamestats.EmbeddedHistory()
		} else {
			var f *os.File
			if f, err = os.Open(*in); err == nil {
				var zr *gzip.Reader
				if zr, err = gzip.NewReader(f); err == nil {
					h, err = gamestats.ReadHistory(zr)
				}
				f.Close()
			}
		}
		if err != nil {
			die(err)
		}
		var cats []*gamestats.Catalogue
		for _, fn := range fl.Args() {
			c, err := gamestats.LoadCatalogue(fn)
			if err != nil {
				die(err)
			}
			cats = append(cats, c)
		}
		added, err := h.AddNewer(cats)
		if err != nil {
			die(err)
		}
		if *out == "" {
			die(errors.New("-out is required"))
		}
		if err := writeGzip(*out, gzip.BestCompression, h.Write); err != nil {
			die(err)
		}
		fmt.Fprintf(os.Stderr, "added %v; %d builds\n", added, len(h.Builds))
	case "notes":
		// Patch notes from the bundled history (or -in history.tsv.gz): every stat that
		// changed from -from to -to, as Markdown, or HTML when -out ends in .htm(l).
		var h *gamestats.History
		var err error
		if *in == "" {
			h, err = gamestats.EmbeddedHistory()
		} else {
			var f *os.File
			if f, err = os.Open(*in); err == nil {
				var zr *gzip.Reader
				if zr, err = gzip.NewReader(f); err == nil {
					h, err = gamestats.ReadHistory(zr)
				}
				f.Close()
			}
		}
		if err != nil {
			die(err)
		}
		ti := len(h.Builds) - 1
		if *to != "" {
			if ti = h.Index(*to); ti < 0 {
				die(fmt.Errorf("build %q not in the history", *to))
			}
		}
		fi := ti - 1
		if *from != "" {
			if fi = h.Index(*from); fi < 0 {
				die(fmt.Errorf("build %q not in the history", *from))
			}
		}
		if fi < 0 || fi == ti {
			die(errors.New("need two different builds"))
		}
		cat := func(i int) *gamestats.Catalogue {
			c := h.Catalogue(i)
			if !*unnamed {
				c = c.Named()
			}
			return c
		}
		var patches []*gamestats.Patch
		if *each {
			patches = gamestats.PatchRange(fi, ti, *newStats, cat)
		} else {
			patches = []*gamestats.Patch{gamestats.PatchNotesOpts(cat(ti), cat(fi), *newStats)}
		}
		w := io.Writer(os.Stdout)
		if *out != "" {
			f, err := os.Create(*out)
			if err != nil {
				die(err)
			}
			defer f.Close()
			w = f
		}
		title := gamestats.PatchNotesTitle(h.Builds[fi], h.Builds[ti])
		lo := strings.ToLower(*out)
		if strings.HasSuffix(lo, ".html") || strings.HasSuffix(lo, ".htm") {
			err = gamestats.WriteHTML(w, title, patches)
		} else {
			err = gamestats.WriteMarkdown(w, title, patches)
		}
		if err != nil {
			die(err)
		}
	case "devpack":
		// Developer pack of an UNSEALED build only: its plaintext tables and English strings.
		s := openStore(*storeDir)
		f, label := dataFS(s, "", *build)
		if *out == "" {
			die(fmt.Errorf("-out is needed"))
		}
		if err := os.MkdirAll(filepath.Join(*out, "game"), 0o755); err != nil {
			die(err)
		}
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
			if err := os.WriteFile(filepath.Join(*out, "game", e.Name()), raw, 0o644); err != nil {
				die(err)
			}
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
		if err := bw.Flush(); err != nil {
			die(err)
		}
		if err := sf.Close(); err != nil {
			die(err)
		}
		fmt.Fprintln(os.Stderr, label, len(lm), "strings")
	default:
		die(fmt.Errorf("unknown command %q", cmd))
	}
}

// writeGzip writes a gzip file through write, and reports any error of the write, the gzip
// stream or the file.
func writeGzip(path string, level int, write func(io.Writer) error) error {
	// Written to a temp file and renamed, so a failed write never leaves a cut-off file.
	tmp := path + ".tmp"
	fo, err := os.Create(tmp)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		fo.Close()
		os.Remove(tmp)
		return err
	}
	zw, err := gzip.NewWriterLevel(fo, level)
	if err != nil {
		return fail(err)
	}
	if err := write(zw); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	if err := fo.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
