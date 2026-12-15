// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command videoaudio looks for the sound of the game's videos.
//
// Newer builds keep no audio inside their Bink 2 videos, so the sound must
// be a Wwise stream played next to the video. This tool reads one build
// (a game folder or a version archive), lists every video with its length
// and audio tracks, reads every sound bank, and reports:
//
//   - Wwise events whose name hash matches a name made from the video name
//     (play_<video>, <video> and some variants), and what they play;
//   - Wwise sources (sounds and music tracks, in bank data or as
//     wwise_streams) whose length matches the video's length.
//
// Output: videos.tsv, events.tsv, matches.tsv and a summary on stdout.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/bink"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	stingray_wwise "github.com/xypwn/filediver/stingray/wwise"
	"github.com/xypwn/filediver/videosound"
	"github.com/xypwn/filediver/wwise"
)

var bkhdKey = &stingray_wwise.BkhdKey

type video struct {
	id       stingray.FileID
	name     string
	frames   int
	duration time.Duration
	tracks   int
	w, h     int
	err      string
}

type source struct {
	bank     string
	object   uint32
	objType  wwise.BnkHircObjectType
	src      wwise.HircSource
	stream   string // wwise_stream name, "" for bank data
	duration time.Duration
	channels int
	rate     int
	err      string
}

var (
	videosOnly bool
	findMode   bool
	pairsMode  bool
	allBanks   bool
)

func main() {
	gameDir := flag.String("game", "", "game folder, its data folder, or version archive folder")
	build := flag.String("build", "", "with an archive: build to read, e.g. 2026-12-08 (default newest)")
	outDir := flag.String("out", ".", "folder for the .tsv files")
	tol := flag.Float64("tol", 0.6, "length match tolerance in seconds")
	flag.BoolVar(&videosOnly, "videos-only", false, "skip the sound banks")
	flag.BoolVar(&findMode, "find", false, "instead of the full report: run the GUI's search (package videosound) for every video and decode each video's best sound, to check it")
	flag.BoolVar(&pairsMode, "pairs", false, "instead of the full report: check the video flow settings pairs (videosound/pairs.tsv) against the build: video found, event followed to its sounds, lengths (pairs.tsv)")
	flag.BoolVar(&allBanks, "all-banks", false, "with -pairs: look for events in every sound bank, not only the cutscene and logo banks (slow)")
	flag.Parse()
	if *gameDir == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*gameDir, *build, *outDir, *tol); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(gameDir, build, outDir string, tol float64) error {
	start := time.Now()
	ctx := context.Background()
	dd, _, err := app.OpenDataSource(ctx, gameDir, build)
	if err != nil {
		return err
	}
	fmt.Printf("opened in %v, %v files\n", time.Since(start).Round(time.Second), len(dd.Files))

	names := hashes.NameMap()
	nameOf := func(h stingray.Hash) string {
		if s, ok := names[h]; ok {
			return s
		}
		return h.String()
	}

	if pairsMode {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return err
		}
		return runPairs(dd, nameOf, outDir)
	}

	// Videos
	var videos []video
	for id := range dd.Files {
		if id.Type != stingray.Sum("bik") && id.Type != stingray.Sum("bk2") {
			continue
		}
		v := video{id: id, name: nameOf(id.Name)}
		b, err := readPrefix(dd, id, 16+64)
		if err != nil {
			v.err = err.Error()
		} else if h, n, err := bink.ParseBasic(b[16:]); err != nil {
			v.err = err.Error()
		} else {
			v.frames, v.duration, v.tracks, v.w, v.h = h.Frames, h.Duration(), n, h.Width, h.Height
		}
		videos = append(videos, v)
	}
	sort.Slice(videos, func(i, j int) bool { return videos[i].name < videos[j].name })
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if findMode {
		return runFind(dd, videos, nameOf, outDir)
	}
	if videosOnly {
		var vb strings.Builder
		vb.WriteString("video\tframes\tseconds\twidth\theight\taudio_tracks\terror\n")
		for _, v := range videos {
			fmt.Fprintf(&vb, "%v\t%v\t%.3f\t%v\t%v\t%v\t%v\n", v.name, v.frames, v.duration.Seconds(), v.w, v.h, v.tracks, v.err)
		}
		return os.WriteFile(filepath.Join(outDir, "videos.tsv"), []byte(vb.String()), 0o644)
	}

	// Banks
	type eventHit struct {
		video, name, bank string
		event             uint32
		targets           []string
	}
	candidates := map[uint32][]string{} // event hash -> "video\tname"
	for _, v := range videos {
		base := path.Base(v.name)
		dir := path.Base(path.Dir(v.name))
		for _, n := range eventNames(base, dir) {
			candidates[wwise.FNV1Hash32(n)] = append(candidates[wwise.FNV1Hash32(n)], v.name+"\t"+n)
		}
	}
	var hits []eventHit
	var sources []source
	nBanks, nBankErr := 0, 0
	for id := range dd.Files {
		if id.Type != stingray.Sum("wwise_bank") {
			continue
		}
		nBanks++
		bankName := nameOf(id.Name)
		data, err := dd.Read(id, stingray.DataMain)
		if err != nil {
			nBankErr++
			continue
		}
		raw, err := stingray_wwise.OpenRawBnk(newReadSeeker(data))
		if err != nil {
			nBankErr++
			continue
		}
		hirc, err := wwise.ReadHirc(raw, bkhdKey)
		if err != nil {
			nBankErr++
			fmt.Fprintf(os.Stderr, "bank %v: %v\n", bankName, err)
			continue
		}
		byID := map[uint32]wwise.HircEntry{}
		for _, e := range hirc.Entries {
			byID[e.ID] = e
		}
		for _, e := range hirc.Entries {
			switch e.Type {
			case wwise.BnkHircObjectEvent:
				for _, c := range candidates[e.ID] {
					vname, ename, _ := strings.Cut(c, "\t")
					hit := eventHit{video: vname, name: ename, bank: bankName, event: e.ID}
					for _, a := range hirc.EventActions(e) {
						ae, ok := byID[a]
						if !ok {
							hit.targets = append(hit.targets, fmt.Sprintf("action %v (other bank)", a))
							continue
						}
						typ, target, _ := hirc.Action(ae)
						t := fmt.Sprintf("action 0x%04x -> %v", typ, target)
						if te, ok := byID[target]; ok {
							t += fmt.Sprintf(" (type 0x%02x", uint8(te.Type))
							for _, s := range hirc.Sources(te) {
								t += fmt.Sprintf(" src %v", s.SourceID)
							}
							t += ")"
						}
						hit.targets = append(hit.targets, t)
					}
					hits = append(hits, hit)
				}
			case wwise.BnkHircObjectSound, wwise.BnkHircObjectMusicTrack:
				for _, s := range hirc.Sources(e) {
					sources = append(sources, source{bank: bankName, object: e.ID, objType: e.Type, src: s})
				}
			}
		}
	}
	fmt.Printf("banks: %v (%v unreadable), sources: %v, event name hits: %v\n", nBanks, nBankErr, len(sources), len(hits))

	// Source lengths. Streams are read once per source ID (header only).
	type lenInfo struct {
		d    time.Duration
		ch   int
		rate int
		name string
		err  string
	}
	lens := map[string]lenInfo{}
	for i := range sources {
		s := &sources[i]
		key := fmt.Sprintf("%v/%v", path.Dir(s.bank), s.src.SourceID)
		if li, ok := lens[key]; ok {
			s.duration, s.channels, s.rate, s.stream, s.err = li.d, li.ch, li.rate, li.name, li.err
			continue
		}
		var li lenInfo
		sid := stingray.FileID{Name: stingray.Sum(key), Type: stingray.Sum("wwise_stream")}
		if _, ok := dd.Files[sid]; ok {
			li.name = key
			b, err := readStreamPrefix(dd, sid, 8192)
			if err != nil {
				li.err = err.Error()
			} else if info, err := wwise.ReadWemInfo(b); err != nil {
				li.err = err.Error()
			} else {
				li.d, li.ch, li.rate = info.Duration(), info.Channels, info.SampleRate
			}
		} else {
			li.err = "in bank data or not found"
		}
		lens[key] = li
		s.duration, s.channels, s.rate, s.stream, s.err = li.d, li.ch, li.rate, li.name, li.err
	}

	// Write videos.tsv
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	var vb strings.Builder
	vb.WriteString("video\tframes\tseconds\twidth\theight\taudio_tracks\terror\n")
	for _, v := range videos {
		fmt.Fprintf(&vb, "%v\t%v\t%.3f\t%v\t%v\t%v\t%v\n", v.name, v.frames, v.duration.Seconds(), v.w, v.h, v.tracks, v.err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "videos.tsv"), []byte(vb.String()), 0o644); err != nil {
		return err
	}
	var eb strings.Builder
	eb.WriteString("video\tevent_name\tevent_id\tbank\ttargets\n")
	for _, h := range hits {
		fmt.Fprintf(&eb, "%v\t%v\t%v\t%v\t%v\n", h.video, h.name, h.event, h.bank, strings.Join(h.targets, "; "))
	}
	if err := os.WriteFile(filepath.Join(outDir, "events.tsv"), []byte(eb.String()), 0o644); err != nil {
		return err
	}

	// Length matches
	var mb strings.Builder
	mb.WriteString("video\tvideo_seconds\tsource_seconds\tdiff\tbank\tobject\tobject_type\tsource_id\tstream\tchannels\trate\n")
	matched := 0
	for _, v := range videos {
		if v.duration == 0 {
			continue
		}
		type m struct {
			s    source
			diff float64
		}
		var ms []m
		seen := map[string]bool{}
		for _, s := range sources {
			if s.duration == 0 {
				continue
			}
			d := s.duration.Seconds() - v.duration.Seconds()
			if math.Abs(d) <= tol {
				k := fmt.Sprintf("%v/%v/%v", s.bank, s.object, s.src.SourceID)
				if seen[k] {
					continue
				}
				seen[k] = true
				ms = append(ms, m{s, d})
			}
		}
		slices.SortFunc(ms, func(a, b m) int {
			return int(math.Copysign(1, math.Abs(a.diff)-math.Abs(b.diff)))
		})
		if len(ms) > 0 {
			matched++
		}
		for i, x := range ms {
			if i >= 12 {
				break
			}
			fmt.Fprintf(&mb, "%v\t%.3f\t%.3f\t%+.3f\t%v\t%v\t0x%02x\t%v\t%v\t%v\t%v\n",
				v.name, v.duration.Seconds(), x.s.duration.Seconds(), x.diff, x.s.bank, x.s.object, uint8(x.s.objType), x.s.src.SourceID, x.s.stream, x.s.channels, x.s.rate)
		}
	}
	if err := os.WriteFile(filepath.Join(outDir, "matches.tsv"), []byte(mb.String()), 0o644); err != nil {
		return err
	}
	withAudio := 0
	for _, v := range videos {
		if v.tracks > 0 {
			withAudio++
		}
	}
	fmt.Printf("videos: %v (%v with own audio), videos with a length match: %v, done in %v\n",
		len(videos), withAudio, matched, time.Since(start).Round(time.Second))
	return nil
}

func eventNames(base, dir string) []string {
	var out []string
	add := func(s string) { out = append(out, s) }
	for _, b := range []string{base, strings.TrimSuffix(base, "_a"), dir + "_" + base} {
		add(b)
		add("play_" + b)
		add("play_" + b + "_audio")
		add("play_" + b + "_sfx")
		add("play_" + b + "_vo")
		add("play_video_" + b)
		add("play_cutscene_" + b)
		add("play_movie_" + b)
		add(b + "_audio")
		add("stop_" + b)
	}
	return out
}

// readPrefix reads the first n bytes of a file's main data, followed by
// its stream or GPU data (Bink videos are split across them).
func readPrefix(dd *stingray.DataDir, id stingray.FileID, n int) ([]byte, error) {
	b, err := dd.ReadAtMost(id, stingray.DataMain, n)
	if err != nil {
		return nil, err
	}
	for _, typ := range []stingray.DataType{stingray.DataStream, stingray.DataGPU} {
		if len(b) >= n {
			break
		}
		infos := dd.Files[id]
		if len(infos) == 0 || !infos[0].Exists(typ) {
			continue
		}
		more, err := dd.ReadAtMost(id, typ, n-len(b))
		if err != nil {
			return nil, err
		}
		b = append(b, more...)
	}
	if len(b) < n {
		return nil, fmt.Errorf("only %v bytes", len(b))
	}
	return b, nil
}

func readStreamPrefix(dd *stingray.DataDir, id stingray.FileID, n int) ([]byte, error) {
	infos := dd.Files[id]
	if len(infos) > 0 && infos[0].Exists(stingray.DataStream) {
		return dd.ReadAtMost(id, stingray.DataStream, n)
	}
	return dd.ReadAtMost(id, stingray.DataMain, n)
}

func newReadSeeker(b []byte) *bytes.Reader { return bytes.NewReader(b) }

func runFind(dd *stingray.DataDir, videos []video, nameOf func(stingray.Hash) string, outDir string) error {
	var ix videosound.Index
	var b strings.Builder
	b.WriteString("video\tvideo_seconds\trank\tbank\tsource_id\tdiff\tchannels\tdecoded_seconds\tdecode_error\n")
	found := 0
	for i, v := range videos {
		if v.duration == 0 {
			continue
		}
		t := time.Now()
		ms := ix.Find(dd, nameOf, v.duration, false, nil)
		if i == 0 {
			fmt.Printf("first search (reads the cutscene/logo banks): %v\n", time.Since(t).Round(time.Millisecond))
		}
		if len(ms) > 0 {
			found++
		}
		for r, m := range ms {
			dec, decErr := "", ""
			if r == 0 {
				wem, err := m.Source.Wem(dd)
				if err != nil {
					decErr = err.Error()
				} else if secs, err := decodeSeconds(wem); err != nil {
					decErr = err.Error()
				} else {
					dec = fmt.Sprintf("%.3f", secs)
				}
			}
			fmt.Fprintf(&b, "%v\t%.3f\t%v\t%v\t%v\t%+.3f\t%v\t%v\t%v\n", v.name, v.duration.Seconds(), r+1, m.Bank, m.SourceID, m.Diff.Seconds(), m.Channels, dec, decErr)
		}
	}
	fmt.Printf("videos: %v, with a sound found in the cutscene/logo banks: %v\n", len(videos), found)
	return os.WriteFile(filepath.Join(outDir, "find.tsv"), []byte(b.String()), 0o644)
}

func decodeSeconds(wem []byte) (float64, error) {
	w, err := wwise.OpenWem(bytes.NewReader(wem))
	if err != nil {
		return 0, err
	}
	n := 0
	for {
		s, err := w.Decode()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return 0, err
		}
		n += len(s) / w.Channels()
	}
	return float64(n) / float64(w.SampleRate()), nil
}

// runPairs checks every pair of videosound/pairs.tsv against the build
// (FORK.md item 88) and lists the videos whose name is unknown, with their
// lengths, to place the pairs that still have only a thin hash.
func runPairs(dd *stingray.DataDir, nameOf func(stingray.Hash) string, outDir string) error {
	// Only the videos the check needs are read: the paired ones and the
	// unnamed ones (reading every video header from an archive is slow).
	readVideo := func(id stingray.FileID) video {
		v := video{id: id, name: nameOf(id.Name)}
		b, err := readPrefix(dd, id, 16+64)
		if err != nil {
			v.err = err.Error()
		} else if h, n, err := bink.ParseBasic(b[16:]); err != nil {
			v.err = err.Error()
		} else {
			v.frames, v.duration, v.tracks, v.w, v.h = h.Frames, h.Duration(), n, h.Width, h.Height
		}
		return v
	}
	paired := map[uint32]bool{}
	for _, p := range videosound.Pairs() {
		paired[p.Thin] = true
	}
	var videos []video
	byThin := map[uint32]video{}
	for id := range dd.Files {
		if id.Type != stingray.Sum("bik") && id.Type != stingray.Sum("bk2") {
			continue
		}
		name := nameOf(id.Name)
		if strings.HasPrefix(name, "0x") {
			v := readVideo(id)
			videos = append(videos, v)
			for _, p := range videosound.PairsFor(id.Name, "") {
				byThin[p.Thin] = v // unnamed video placed by its file hash
			}
		} else if paired[videosound.VideoThin(name)] {
			byThin[videosound.VideoThin(name)] = readVideo(id)
		}
	}
	sort.Slice(videos, func(i, j int) bool { return videos[i].name < videos[j].name })
	var u strings.Builder
	u.WriteString("file\tframes\tseconds\twidth\theight\taudio_tracks\n")
	for _, v := range videos {
		if strings.HasPrefix(v.name, "0x") {
			fmt.Fprintf(&u, "%v\t%v\t%.3f\t%v\t%v\t%v\n", v.name, v.frames, v.duration.Seconds(), v.w, v.h, v.tracks)
		}
	}
	if err := os.WriteFile(filepath.Join(outDir, "unnamed-videos.tsv"), []byte(u.String()), 0o644); err != nil {
		return err
	}
	var ix videosound.Index
	var b strings.Builder
	b.WriteString("video\thow\tevent\tvideo_seconds\ttable_seconds\tbank\tsource_id\tsound_seconds\tdecoded_seconds\tnote\n")
	ok := 0
	for _, p := range videosound.Pairs() {
		v, have := byThin[p.Thin]
		vs := ""
		if have {
			vs = fmt.Sprintf("%.3f", v.duration.Seconds())
		}
		if p.Start == 0 {
			fmt.Fprintf(&b, "%v\t%v\t\t%v\t\t\t\t\t\tno event in the table\n", p.Video, p.How, vs)
			continue
		}
		fmt.Printf("%v %08x\n", p.Video, p.Start)
		srcs := ix.FindEvent(dd, nameOf, p.Start, allBanks, nil)
		note := "event followed"
		if len(srcs) == 0 {
			note = "event not followed; source hint"
			for _, id := range p.Sources {
				if s, found := ix.FindSource(dd, nameOf, id, allBanks, nil); found {
					srcs = append(srcs, s)
				}
			}
		}
		if len(srcs) == 0 {
			fmt.Fprintf(&b, "%v\t%v\t%08x\t%v\t%.3f\t\t\t\t\tno sound found\n", p.Video, p.How, p.Start, vs, p.Length.Seconds())
			continue
		}
		ok++
		for i, s := range srcs {
			if i >= 3 {
				break
			}
			dec := ""
			if i == 0 {
				if wem, err := s.Wem(dd); err != nil {
					dec = "error: " + err.Error()
				} else if secs, err := decodeSeconds(wem); err != nil {
					dec = "error: " + err.Error()
				} else {
					dec = fmt.Sprintf("%.3f", secs)
				}
			}
			fmt.Fprintf(&b, "%v\t%v\t%08x\t%v\t%.3f\t%v\t%v\t%.3f\t%v\t%v (%v sounds)\n", p.Video, p.How, p.Start, vs, p.Length.Seconds(), s.Bank, s.SourceID, s.Duration.Seconds(), dec, note, len(srcs))
		}
	}
	fmt.Printf("pairs: %v, with a sound found: %v\n", len(videosound.Pairs()), ok)
	return os.WriteFile(filepath.Join(outDir, "pairs.tsv"), []byte(b.String()), 0o644)
}
