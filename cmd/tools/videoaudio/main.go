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
	"os/exec"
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

var bkhdKey = &wwise.BkhdXorKey{Version: 0x0000008c ^ 0x9211bc20, ID: 0x50c63a23 ^ 0xf3d64a1b}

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
	dumpAudio  string
	videosOnly bool
	findMode   bool
)

func main() {
	gameDir := flag.String("game", "", "game folder or version archive folder")
	build := flag.String("build", "", "with an archive: build to read, e.g. 2026-12-08 (default newest)")
	outDir := flag.String("out", ".", "folder for the .tsv files")
	tol := flag.Float64("tol", 0.6, "length match tolerance in seconds")
	flag.StringVar(&dumpAudio, "dump-audio", "", "folder: for each video with its own audio, write the track as an audio-only .bik and (when ffmpeg is on PATH) a .wav, to check the Bink container reader")
	flag.BoolVar(&videosOnly, "videos-only", false, "skip the sound banks")
	flag.BoolVar(&findMode, "find", false, "instead of the full report: run the GUI's search (package videosound) for every video and decode each video's best sound, to check it")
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
	var dd *stingray.DataDir
	var err error
	progress := func(curr, total int) {}
	if fi, statErr := os.Stat(filepath.Join(gameDir, "index")); statErr == nil && fi.IsDir() {
		dd, _, err = app.OpenArchivedDataDir(ctx, gameDir, build, progress)
	} else {
		dd, err = stingray.OpenDataDir(ctx, filepath.Join(gameDir, "data"), progress)
	}
	if err != nil {
		return err
	}
	fmt.Printf("opened in %v, %v files\n", time.Since(start).Round(time.Second), len(dd.Files))

	names := map[stingray.Hash]string{}
	for _, s := range hashes.ParseHashes(hashes.Hashes) {
		names[stingray.Sum(s)] = s
	}
	nameOf := func(h stingray.Hash) string {
		if s, ok := names[h]; ok {
			return s
		}
		return h.String()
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
	if dumpAudio != "" {
		if err := dumpVideoAudio(dd, videos, dumpAudio); err != nil {
			return err
		}
	}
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

func dumpVideoAudio(dd *stingray.DataDir, videos []video, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ffmpeg, _ := exec.LookPath("ffmpeg")
	for _, v := range videos {
		if v.tracks == 0 {
			continue
		}
		data, err := readWhole(dd, v.id)
		if err != nil {
			fmt.Printf("dump %v: %v\n", v.name, err)
			continue
		}
		b := data[16:]
		h, err := bink.Parse(b)
		if err != nil {
			fmt.Printf("dump %v: %v\n", v.name, err)
			continue
		}
		for t, tr := range h.Audio {
			out, err := bink.AudioOnly(b, h, t, 0)
			if err != nil {
				fmt.Printf("dump %v track %v: %v\n", v.name, t, err)
				continue
			}
			base := filepath.Join(dir, strings.ReplaceAll(v.name, "/", "_")+fmt.Sprintf(".track%v", t))
			if err := os.WriteFile(base+".bik", out, 0o644); err != nil {
				return err
			}
			res := "no ffmpeg"
			if ffmpeg != "" {
				cmd := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "bink", "-i", base+".bik", "-map", "0:a:0", base+".wav")
				o, err := cmd.CombinedOutput()
				if err != nil {
					res = fmt.Sprintf("ffmpeg failed: %v %s", err, strings.TrimSpace(string(o)))
				} else {
					res = "wav ok"
					if len(o) > 0 {
						res += " (ffmpeg said: " + strings.TrimSpace(string(o)) + ")"
					}
				}
			}
			fmt.Printf("dump %v (%c, extra %v) track %v: %v Hz flags 0x%04x, %v frames -> %v\n",
				v.name, h.Revision, h.ExtraSize, t, tr.SampleRate, tr.Flags, h.Frames, res)
		}
	}
	return nil
}

func readWhole(dd *stingray.DataDir, id stingray.FileID) ([]byte, error) {
	b, err := dd.Read(id, stingray.DataMain)
	if err != nil {
		return nil, err
	}
	infos := dd.Files[id]
	for _, typ := range []stingray.DataType{stingray.DataStream, stingray.DataGPU} {
		if len(infos) > 0 && infos[0].Exists(typ) {
			more, err := dd.Read(id, typ)
			if err != nil {
				return nil, err
			}
			return append(b, more...), nil
		}
	}
	return b, nil
}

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
