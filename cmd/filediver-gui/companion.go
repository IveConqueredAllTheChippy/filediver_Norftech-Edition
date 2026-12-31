// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Companion mode (FORK.md item 77): Filediver, BuildArchiver (repository
// Norftech-HD2-Archive) and the Patch Exporter (Norftech-HD2-Patch-Exporter)
// in one folder. Filediver ships the cut-content list (hashes and names only,
// no game data) and the list of game builds (Steam depot manifest ids, which
// Steam publishes); the user picks cut assets and a build, and
//
//   - Download: BuildArchiver signs in with the user's own Steam account and
//     fetches only the chunks that hold those files and what they use (its
//     "lean" download) into a local store, which Filediver can open;
//   - Download as patch: the same, then the Patch Exporter writes the files
//     as <archive>.patch_N (or a plain archive) into the export folder.
//
// The tools only make files. Nothing is copied into a game install; that is
// up to the user.

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

const (
	companionWindowName = "Cut content downloads"
	buildArchiverExe    = "BuildArchiver.Cli"
)

var companionWindowTitle = fnt.I.Download + " " + companionWindowName

// companion-builds.json: the game's builds with their Steam depot manifest ids
// and patch titles (BuildArchiver's builds.json format). Copied into a new
// store so BuildArchiver knows which build is which; "Check for new builds"
// adds newer ones from Steam.
//
//go:embed data/companion-builds.json
var embeddedCompanionBuilds []byte

type companionSettings struct {
	Store     string
	User      string
	BuildMode string // first, last, pick
	Build     string // the picked build
	Deps      string // full, direct, none
	Patch     int
	Loose     bool
}

// companionJob is one run: a lean download per build, one after another.
type companionJob struct {
	mu       sync.Mutex
	lines    []string
	running  bool
	failed   string
	done     bool
	cur      string
	proc     *os.Process
	canceled bool
	patchDir string
	looseDir string   // set when the plain archive was written as a game folder (opens in Filediver)
	builds   []string // builds downloaded (for "Open in Filediver")
}

func (j *companionJob) say(s string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.lines = append(j.lines, s)
	if len(j.lines) > 2000 {
		j.lines = slices.Delete(j.lines, 0, len(j.lines)-2000)
	}
}

type companionWindow struct {
	loaded    bool
	settings  companionSettings
	rows      []cutRow
	rowsErr   error
	builds    []string // build labels of the shipped list (and the store's, if newer)
	openBuild string   // build "Open the download folder" opens

	query     string
	typ       string
	types     []string
	namedOnly bool
	shown     []int
	dirty     bool
	sel       map[stingray.FileID]bool

	job *companionJob
	msg string

	sizes *leanSizeTable // FORK.md item 89 (nil: no table next to Filediver)
}

func (a *guiApp) companionDir() string { return filepath.Join(a.downloadsDir, "companion") }

func (w *companionWindow) load(a *guiApp) {
	w.loaded = true
	w.settings = companionSettings{
		Store:     filepath.Join(a.downloadsDir, "companion", "store"),
		BuildMode: "first",
		Deps:      "full",
	}
	if b, err := os.ReadFile(filepath.Join(a.companionDir(), "settings.json")); err == nil {
		readJSON(b, &w.settings)
	}
	w.rows, w.rowsErr = loadCutContent(builtinCutContent)
	w.sizes = loadLeanSizes()
	types := map[string]bool{}
	for _, r := range w.rows {
		types[r.typeName] = true
	}
	w.types = typeChoices(types)
	w.builds = companionBuildLabels(embeddedCompanionBuilds)
	if b, err := os.ReadFile(filepath.Join(w.settings.Store, "builds.json")); err == nil {
		if l := companionBuildLabels(b); len(l) > len(w.builds) {
			w.builds = l
		}
	}
	w.dirty = true
}

func (w *companionWindow) save(a *guiApp) {
	os.MkdirAll(a.companionDir(), 0777)
	if b, err := writeJSON(&w.settings); err == nil {
		os.WriteFile(filepath.Join(a.companionDir(), "settings.json"), b, 0666)
	}
}

// companionBuildLabels lists the build labels of a builds.json, as BuildArchiver
// and the cut list write them ("2024-02-08", "2025-12-02 prod_slim").
func companionBuildLabels(b []byte) []string {
	var list map[string]map[string]json.RawMessage
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	var out []string
	for branch, dates := range list {
		for date := range dates {
			if branch == "None" {
				out = append(out, date)
			} else {
				out = append(out, date+" "+branch)
			}
		}
	}
	sort.Strings(out)
	return out
}

// companionToolPath finds BuildArchiver.Cli or patch-exporter: next to
// Filediver, then (patch-exporter) in the extensions folder.
func (a *guiApp) companionToolPath(name string) string {
	exe := name
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	var dirs []string
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self))
	}
	dirs = append(dirs, filepath.Join(a.downloadsDir, name))
	for _, d := range dirs {
		p := filepath.Join(d, exe)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// steamAccountName: Steam account names are letters, digits and underscores.
var steamAccountName = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func (w *companionWindow) filter() {
	w.dirty = false
	w.shown = w.shown[:0]
	q := parseQuery(w.query)
	for i, r := range w.rows {
		if w.typ != "" && r.typeName != w.typ {
			continue
		}
		if w.namedOnly && r.name == "" {
			continue
		}
		if !q.match(r.searchText) {
			continue
		}
		w.shown = append(w.shown, i)
	}
}

// buildOf is the build a ticked row is downloaded from.
func (w *companionWindow) buildOf(r cutRow) string {
	switch w.settings.BuildMode {
	case "last":
		if r.last != "" {
			return r.last
		}
	case "pick":
		if w.settings.Build != "" {
			return w.settings.Build
		}
	}
	return r.first
}

// inBuild reports whether a row's file exists in a build (by its first and
// last build; labels start with the date, so they sort by date).
func inBuild(r cutRow, build string) bool {
	d := build
	if len(d) > 10 {
		d = d[:10]
	}
	first, last := r.first, r.last
	if len(first) > 10 {
		first = first[:10]
	}
	if len(last) > 10 {
		last = last[:10]
	}
	return d >= first && (last == "" || d <= last)
}

// groups returns the ticked rows by build, oldest build first.
func (w *companionWindow) groups() (order []string, by map[string][]cutRow) {
	by = map[string][]cutRow{}
	for _, r := range w.rows {
		if w.sel[r.id] {
			b := w.buildOf(r)
			by[b] = append(by[b], r)
		}
	}
	for b := range by {
		order = append(order, b)
	}
	sort.Strings(order)
	return order, by
}

// start runs BuildArchiver's lean download for each build of the ticked
// rows; asPatch also writes them as a patch archive.
func (w *companionWindow) start(a *guiApp, asPatch bool) error {
	ba := a.companionToolPath(buildArchiverExe)
	pe := a.companionToolPath(patchExporterExeName)
	switch {
	case ba == "":
		return errors.New(buildArchiverExe + " was not found next to Filediver")
	case pe == "":
		return errors.New(patchExporterExeName + " was not found next to Filediver or under Extensions")
	case !steamAccountName.MatchString(w.settings.User):
		return errors.New("enter your Steam account name (letters, digits and _)")
	case strings.TrimSpace(w.settings.Store) == "":
		return errors.New("choose a folder for the downloads")
	}
	store, err := filepath.Abs(w.settings.Store)
	if err != nil {
		return err
	}
	if looksLikeGameInstall(store) {
		return errors.New("the download folder is inside a game install or Steam library: choose a folder of its own")
	}
	switch w.settings.Deps {
	case "full", "direct", "none":
	default:
		w.settings.Deps = "full"
	}
	var patchRoot string
	if asPatch {
		if strings.TrimSpace(a.preferences.ExportOutputDir) == "" {
			return errors.New("set an export folder first (the patch goes into its patches folder)")
		}
		if patchRoot, err = filepath.Abs(filepath.Join(a.preferences.ExportOutputDir, "patches")); err != nil {
			return err
		}
		if looksLikeGameInstall(patchRoot) {
			return errors.New("the export folder is inside a game install or Steam library: choose another one")
		}
	}
	if err := companionPrepareStore(store); err != nil {
		return err
	}
	order, by := w.groups()
	for _, b := range order {
		if !companionBuildLabel.MatchString(b) {
			return fmt.Errorf("%q is not a build name like 2024-02-08", b)
		}
	}
	if len(order) == 0 {
		return errors.New("tick some files first")
	}
	stamp := time.Now().Format("20060102-150405")
	jobDir := filepath.Join(a.companionDir(), "jobs", stamp)
	if err := os.MkdirAll(jobDir, 0777); err != nil {
		return err
	}
	j := &companionJob{running: true}
	if asPatch {
		j.patchDir = filepath.Join(patchRoot, stamp)
	}
	// One patch for every build: BuildArchiver only downloads, then the patch
	// exporter writes each file from its own build (entries named "@build").
	// Build names with a space can't be written that way: then each build
	// gets its own patch, as before.
	onePatch := asPatch && !slices.ContainsFunc(order, func(b string) bool { return strings.ContainsAny(b, " \t,#@") })
	var combined []string
	type run struct {
		build string
		args  []string
	}
	var runs []run
	for i, b := range order {
		var lines []string
		for _, r := range by[b] {
			lines = append(lines, fmt.Sprintf("0x%016x:0x%016x\t# %v", r.id.Type.Value, r.id.Name.Value, cmpOr(r.name, r.typeName)))
		}
		list := filepath.Join(jobDir, fmt.Sprintf("files-%d.txt", i+1))
		if err := os.WriteFile(list, []byte(strings.Join(lines, "\n")+"\n"), 0666); err != nil {
			return err
		}
		args := []string{"lean", "--store", store, "--user", w.settings.User, "--build", b,
			"--list", list, "--no-cut", "--deps", w.settings.Deps, "--patch-exporter", pe}
		if asPatch && !onePatch {
			out := j.patchDir
			if len(order) > 1 {
				out = filepath.Join(j.patchDir, strings.ReplaceAll(b, " ", "_"))
			}
			args = append(args, "--patch-out", out)
			if w.settings.Loose {
				args = append(args, "--loose")
			} else {
				args = append(args, "--patch", strconv.Itoa(w.settings.Patch))
			}
		}
		runs = append(runs, run{b, args})
	}
	var exportArgs []string
	if onePatch {
		// Kits, mounts and masks of a plain archive come from one build's tables:
		// the exporter takes the build of the first file listed, so the build
		// most of the ticked files come from (the newest of equals) goes first.
		main := order[len(order)-1]
		for _, b := range order {
			if len(by[b]) > len(by[main]) {
				main = b
			}
		}
		for _, b := range append([]string{main}, slices.DeleteFunc(slices.Clone(order), func(x string) bool { return x == main })...) {
			for _, r := range by[b] {
				combined = append(combined, fmt.Sprintf("0x%016x:0x%016x@%v\t# %v", r.id.Type.Value, r.id.Name.Value, b, cmpOr(r.name, r.typeName)))
			}
		}
		list := filepath.Join(jobDir, "files-all-builds.txt")
		if err := os.WriteFile(list, []byte(strings.Join(combined, "\n")+"\n"), 0666); err != nil {
			return err
		}
		if w.settings.Loose {
			// the patch exporter (0.1.1 on) writes a game folder layout: data\ with
			// data\game\ and the build's tables, so Filediver opens it as it is
			j.looseDir = j.patchDir
		}
		exportArgs = []string{"export", "-source", store, "-list", list, "-deps", w.settings.Deps, "-out", j.patchDir}
		if w.settings.Loose {
			exportArgs = append(exportArgs, "-loose")
		} else {
			exportArgs = append(exportArgs, "-patch", strconv.Itoa(w.settings.Patch))
		}
	}
	w.job = j
	logPath := filepath.Join(jobDir, "log.txt")
	go func() {
		logf, _ := os.Create(logPath)
		if logf != nil {
			defer logf.Close()
		}
		say := func(s string) {
			j.say(s)
			if logf != nil {
				fmt.Fprintln(logf, s)
			}
		}
		for _, r := range runs {
			j.mu.Lock()
			stop := j.canceled
			j.cur = r.build
			j.mu.Unlock()
			if stop {
				break
			}
			say(fmt.Sprintf("== %v: %v files", r.build, len(by[r.build])))
			if err := companionRun(j, ba, r.args, say); err != nil {
				j.mu.Lock()
				j.failed = fmt.Sprintf("%v: %v", r.build, err)
				j.running = false
				j.mu.Unlock()
				say("FAILED: " + err.Error())
				return
			}
			j.mu.Lock()
			j.builds = append(j.builds, r.build)
			j.mu.Unlock()
		}
		j.mu.Lock()
		stop := j.canceled
		j.mu.Unlock()
		if exportArgs != nil && !stop {
			j.mu.Lock()
			j.cur = "the patch"
			j.mu.Unlock()
			say(fmt.Sprintf("== writing one %v with the files of %v build(s), each from its own build", map[bool]string{true: "plain archive", false: "patch"}[j.looseDir != ""], len(order)))
			err := companionRun(j, pe, exportArgs, say)
			if err == nil && j.looseDir != "" {
				err = companionLooseLayout(j.looseDir)
			}
			if err != nil {
				j.mu.Lock()
				j.failed = "writing the patch: " + err.Error()
				j.running = false
				j.mu.Unlock()
				say("FAILED: " + err.Error())
				return
			}
		}
		j.mu.Lock()
		j.running, j.done = false, !j.canceled
		stopped := j.canceled
		j.mu.Unlock()
		if stopped {
			say("Stopped.")
		} else {
			say("Done.")
		}
	}()
	return nil
}

// skipLine reads r up to the end of the current line. It reports whether
// there is more to read.
func skipLine(r io.Reader) bool {
	var b [1]byte
	for {
		n, err := r.Read(b[:])
		if n == 1 && (b[0] == '\n' || b[0] == '\r') {
			return true
		}
		if err != nil {
			return false
		}
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// companionPrepareStore makes the store folder and gives it the shipped build
// list when it has none.
func companionPrepareStore(store string) error {
	if err := os.MkdirAll(store, 0777); err != nil {
		return err
	}
	p := filepath.Join(store, "builds.json")
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	return os.WriteFile(p, embeddedCompanionBuilds, 0666)
}

// companionRun runs one BuildArchiver command without a console window,
// passing its output to say line by line.
func companionRun(j *companionJob, exe string, args []string, say func(string)) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	hideConsole(cmd)
	// Stop kills BuildArchiver; the patch exporter it started may still hold the
	// output pipe for a moment: don't wait for it forever.
	cmd.WaitDelay = 5 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.Stdin = nil // no console: a missing sign-in fails instead of waiting for a password
	if err := cmd.Start(); err != nil {
		return err
	}
	j.mu.Lock()
	j.proc = cmd.Process
	j.mu.Unlock()
	j.mu.Lock()
	if j.canceled { // Stop pressed while it was starting
		go killTree(cmd.Process)
	}
	j.mu.Unlock()
	done := make(chan struct{})
	go func() {
		for {
			sc := bufio.NewScanner(pr)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			sc.Split(scanLinesCR)
			for sc.Scan() {
				if t := strings.TrimSpace(sc.Text()); t != "" {
					say(sc.Text())
				}
			}
			if !errors.Is(sc.Err(), bufio.ErrTooLong) {
				break
			}
			// a line over 1 MiB: skip the rest of it, keep reading the output
			say("(a very long line was left out)")
			if !skipLine(pr) {
				break
			}
		}
		io.Copy(io.Discard, pr) // never leave the program blocked on a full pipe
		close(done)
	}()
	err := cmd.Wait()
	pw.Close()
	<-done
	j.mu.Lock()
	j.proc = nil
	canceled := j.canceled
	j.mu.Unlock()
	switch {
	case canceled:
		return errors.New("stopped (downloaded chunks are kept; start again to continue)")
	case err != nil:
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			if strings.Contains(strings.ToLower(filepath.Base(exe)), "patch-exporter") {
				return errors.New("the patch exporter stopped (see the log above)")
			}
			return errors.New("BuildArchiver stopped (see the log above; if it asked for a password, press \"Sign in to Steam\" first)")
		}
		return err
	}
	return nil
}

// scanLinesCR splits output at \n or \r (progress lines redrawn with \r).
func scanLinesCR(data []byte, atEOF bool) (advance int, token []byte, err error) {
	for i, c := range data {
		if c == '\n' || c == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// companionBuildLabel is a build label as BuildArchiver writes them: a date,
// optionally a branch ("2025-12-02 prod_slim").
var companionBuildLabel = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}( [A-Za-z0-9_]+)?$`)

// looksLikeGameInstall refuses folders inside a Steam library or a game
// install (the downloads and patches never go there; copying a patch into a
// game is up to the user).
func looksLikeGameInstall(dir string) bool {
	low := strings.ToLower(filepath.ToSlash(dir))
	if strings.Contains(low, "/steamapps/") || strings.HasSuffix(low, "/steamapps") {
		return true
	}
	for d := dir; ; {
		for _, marker := range []string{"bin/helldivers2.exe", "data/game.dll", "bin/game.dll", "steam_api64.dll"} {
			if _, err := os.Stat(filepath.Join(d, filepath.FromSlash(marker))); err == nil {
				return true
			}
		}
		up := filepath.Dir(d)
		if up == d {
			return false
		}
		d = up
	}
}

// signIn opens BuildArchiver in a console window of its own to sign in to
// Steam (password and Steam Guard are typed there, never into Filediver) and
// to add builds newer than the shipped list. The sign-in is remembered by
// BuildArchiver for the downloads.
func (w *companionWindow) signIn(a *guiApp) error {
	ba := a.companionToolPath(buildArchiverExe)
	if ba == "" {
		return errors.New(buildArchiverExe + " was not found next to Filediver")
	}
	if !steamAccountName.MatchString(w.settings.User) {
		return errors.New("enter your Steam account name (letters, digits and _)")
	}
	store, err := filepath.Abs(w.settings.Store)
	if err != nil {
		return err
	}
	if looksLikeGameInstall(store) {
		return errors.New("the download folder is inside a game install or Steam library: choose a folder of its own")
	}
	if err := companionPrepareStore(store); err != nil {
		return err
	}
	cmd := exec.Command(ba, "check", "--store", store, "--user", w.settings.User)
	cmd.Dir = filepath.Dir(ba)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (j *companionJob) cancel() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.canceled = true
	if j.proc != nil {
		go killTree(j.proc) // BuildArchiver and the patch exporter it started
	}
}

func (a *guiApp) drawCompanionWindow() {
	if !a.isCompanionOpen {
		return
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(820, 640), imgui.CondFirstUseEver)
	defer imgui.End()
	if !imgui.BeginV(companionWindowTitle, &a.isCompanionOpen, 0) {
		return
	}
	w := &a.companion
	if !w.loaded {
		w.load(a)
	}
	grey := imgui.NewVec4(0.75, 0.75, 0.75, 1)
	changed := false

	ba := a.companionToolPath(buildArchiverExe)
	pe := a.companionToolPath(patchExporterExeName)
	if imgui.CollapsingHeaderBoolPtrV("Tools and Steam", nil, imgui.TreeNodeFlagsDefaultOpen*boolFlag(ba == "" || pe == "" || w.settings.User == "")) {
		tool := func(name, path, where string) {
			if path != "" {
				imutils.Textcf(grey, "%v: %v", name, path)
			} else {
				imutils.Textcf(imgui.NewVec4(0.95, 0.6, 0.4, 1), "%v: not found. %v", name, where)
			}
		}
		tool("BuildArchiver", ba, "Put BuildArchiver.Cli.exe next to Filediver (from the Norftech-HD2-Archive release).")
		tool("Patch Exporter", pe, "Put patch-exporter.exe next to Filediver, or download it under Tools > Patch Exporter.")
		imutils.Textcf(grey, "Your account name and the download log are kept only in Filediver's data folder (%v).", a.companionDir())
		imgui.SetNextItemWidth(imutils.S(420))
		if imgui.InputTextWithHint("Download folder##cstore", "a folder of its own", &w.settings.Store, 0, nil) {
			changed = true
		}
		imgui.SetItemTooltip("BuildArchiver keeps what it downloads here (a game version archive that holds\nonly the downloaded parts). Not a game install.")
		imgui.SetNextItemWidth(imutils.S(200))
		if imgui.InputTextWithHint("Steam account##cuser", "account name", &w.settings.User, 0, nil) {
			changed = true
		}
		imgui.SetItemTooltip("Your own Steam account, which must own the game. Filediver never sees your password.")
		imgui.SameLine()
		imgui.BeginDisabledV(ba == "")
		if imgui.Button(fnt.I.Login + " Sign in to Steam / check for new builds") {
			if err := w.signIn(a); err != nil {
				w.msg = err.Error()
			} else {
				w.msg = ""
			}
		}
		imgui.EndDisabled()
		imgui.SetItemTooltip("Opens BuildArchiver in a window of its own: type your password and Steam Guard code there.\n" +
			"It remembers the sign-in (a Steam token, never the password) for the downloads,\nand adds game builds newer than Filediver's list.")
		imutils.Textcf(grey, "Uses your own Steam account and files; Filediver ships only names and hashes. Nothing goes into a game install.")
	}

	imgui.SeparatorText("Cut content")
	if w.rowsErr != nil {
		imutils.TextError(w.rowsErr)
		return
	}
	imgui.SetNextItemWidth(imutils.S(260))
	if imgui.InputTextWithHint("##cq", fnt.I.Search+" Filter", &w.query, 0, nil) {
		w.dirty = true
	}
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(140))
	tl := w.typ
	if tl == "" {
		tl = "All types"
	}
	if imgui.BeginCombo("##ctype", tl) {
		for _, t := range w.types {
			l := t
			if l == "" {
				l = "All types"
			}
			if imgui.SelectableBoolV(l, w.typ == t, 0, imgui.NewVec2(0, 0)) {
				w.typ, w.dirty = t, true
			}
		}
		imgui.EndCombo()
	}
	imgui.SameLine()
	if imgui.Checkbox("Named only##cn", &w.namedOnly) {
		w.dirty = true
	}
	if w.dirty {
		w.filter()
	}
	imgui.SameLine()
	if imgui.Button("Tick shown##c") {
		if w.sel == nil {
			w.sel = map[stingray.FileID]bool{}
		}
		for _, i := range w.shown {
			w.sel[w.rows[i].id] = true
		}
	}
	imgui.SameLine()
	if imgui.Button("Untick all##c") {
		clear(w.sel)
	}
	nSel, size := 0, int64(0)
	for _, r := range w.rows {
		if w.sel[r.id] {
			nSel++
			size += r.size
		}
	}
	imgui.SameLine()
	imutils.TextDisabled(fmt.Sprintf("%v shown, %v ticked (%.1f MiB without what they use)", len(w.shown), nSel, float64(size)/(1<<20)))

	tableH := imgui.ContentRegionAvail().Y - imutils.S(230)
	if imgui.BeginTableV("##ctable", 6, imgui.TableFlagsRowBg|imgui.TableFlagsScrollY|imgui.TableFlagsBordersInnerV|imgui.TableFlagsResizable,
		imgui.NewVec2(0, max(tableH, imutils.S(120))), 0) {
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableSetupColumnV("", imgui.TableColumnFlagsWidthFixed, imutils.S(24), 0)
		imgui.TableSetupColumnV("Name or hash", imgui.TableColumnFlagsWidthStretch, 0, 0)
		imgui.TableSetupColumnV("Type", imgui.TableColumnFlagsWidthFixed, imutils.S(110), 0)
		imgui.TableSetupColumnV("First build", imgui.TableColumnFlagsWidthFixed, imutils.S(90), 0)
		imgui.TableSetupColumnV("Last build", imgui.TableColumnFlagsWidthFixed, imutils.S(90), 0)
		imgui.TableSetupColumnV("Size", imgui.TableColumnFlagsWidthFixed, imutils.S(70), 0)
		imgui.TableHeadersRow()
		clip := imgui.NewListClipper()
		clip.Begin(int32(len(w.shown)))
		for clip.Step() {
			for k := clip.DisplayStart(); k < clip.DisplayEnd(); k++ {
				r := w.rows[w.shown[k]]
				imgui.TableNextRow()
				imgui.TableNextColumn()
				on := w.sel[r.id]
				if imgui.Checkbox(fmt.Sprintf("##ct%v%v", r.id.Name.Value, r.id.Type.Value), &on) {
					if w.sel == nil {
						w.sel = map[stingray.FileID]bool{}
					}
					if on {
						w.sel[r.id] = true
					} else {
						delete(w.sel, r.id)
					}
				}
				imgui.TableNextColumn()
				imgui.TextUnformatted(cmpOr(r.name, r.id.Name.String()))
				imgui.TableNextColumn()
				imgui.TextUnformatted(r.typeName)
				imgui.TableNextColumn()
				imgui.TextUnformatted(r.first)
				imgui.TableNextColumn()
				imgui.TextUnformatted(r.last)
				imgui.TableNextColumn()
				imgui.TextUnformatted(fmt.Sprintf("%.1f KiB", float64(r.size)/1024))
			}
		}
		clip.Destroy()
		imgui.EndTable()
	}

	imgui.SeparatorText("Download")
	imgui.TextUnformatted("Take each file from")
	for _, c := range [][2]string{{"first", "the first build that had it"}, {"last", "the last build that had it"}, {"pick", "this build:"}} {
		imgui.SameLine()
		if imgui.RadioButtonBool(c[1]+"##cbm"+c[0], w.settings.BuildMode == c[0]) {
			w.settings.BuildMode, changed = c[0], true
		}
	}
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(170))
	if imgui.BeginCombo("##cbuild", cmpOr(w.settings.Build, "pick a build")) {
		for _, b := range w.builds {
			if imgui.SelectableBoolV(b, w.settings.Build == b, 0, imgui.NewVec2(0, 0)) {
				w.settings.Build, w.settings.BuildMode, changed = b, "pick", true
			}
		}
		imgui.EndCombo()
	}
	if w.settings.BuildMode == "pick" && w.settings.Build != "" {
		miss := 0
		for _, r := range w.rows {
			if w.sel[r.id] && !inBuild(r, w.settings.Build) {
				miss++
			}
		}
		if miss > 0 {
			imutils.Textcf(imgui.NewVec4(0.95, 0.6, 0.4, 1), "%v ticked files are not in %v (outside their first..last builds); they will be reported missing.", miss, w.settings.Build)
		}
	}
	imgui.TextUnformatted("With")
	for _, d := range [][3]string{
		{"full", "everything they use", "Materials, textures, bones, state machine, animations... all the way down: what Filediver needs to show them."},
		{"direct", "what they use directly", "Only the files they name themselves."},
		{"none", "only these files", "Just the ticked files."},
	} {
		imgui.SameLine()
		if imgui.RadioButtonBool(d[1]+"##cdeps"+d[0], w.settings.Deps == d[0]) {
			w.settings.Deps, changed = d[0], true
		}
		imutils.SetItemTooltip(d[2])
	}
	if imgui.Checkbox("Patch as a plain archive (opens in Filediver as a game folder, no patch number)##cloose", &w.settings.Loose) {
		changed = true
	}
	if !w.settings.Loose {
		imgui.SameLine()
		imgui.SetNextItemWidth(imutils.S(90))
		p := int32(w.settings.Patch)
		if imgui.InputInt("Patch number##cpn", &p) {
			w.settings.Patch, changed = max(0, int(p)), true
		}
	}
	if changed {
		w.save(a)
	}

	if nSel > 0 {
		order, by := w.groups()
		imutils.Textcf(grey, "%v", companionSizeText(w.sizes, order, by, w.settings.Deps))
	}

	running := w.job != nil && func() bool { w.job.mu.Lock(); defer w.job.mu.Unlock(); return w.job.running }()
	imgui.BeginDisabledV(running || nSel == 0 || ba == "" || pe == "")
	if imgui.Button(fnt.I.Download + " Download") {
		w.msg = ""
		if err := w.start(a, false); err != nil {
			w.msg = err.Error()
		}
	}
	imgui.SetItemTooltip("Fetch only the parts of the game that hold these files (and what they use) into the download folder.\nThen \"Open in Filediver\" shows them.")
	imgui.SameLine()
	if imgui.Button(fnt.I.Package2 + " Download as patch") {
		w.msg = ""
		if err := w.start(a, true); err != nil {
			w.msg = err.Error()
		}
	}
	imutils.SetItemTooltip(fmt.Sprintf("Download, then write the files as a patch archive into\n%v", filepath.Join(a.preferences.ExportOutputDir, "patches", "<time>")))
	imgui.EndDisabled()
	if running {
		imgui.SameLine()
		if imgui.Button(fnt.I.Cancel + " Stop##cstop") {
			w.job.cancel()
		}
	}
	if w.msg != "" {
		imutils.TextError(errors.New(w.msg))
	}
	if j := w.job; j != nil {
		w.drawJob(a, j, grey)
	}
}

func (w *companionWindow) drawJob(a *guiApp, j *companionJob, grey imgui.Vec4) {
	j.mu.Lock()
	lines := slices.Clone(j.lines)
	running, failed, done, cur, builds, patchDir, looseDir := j.running, j.failed, j.done, j.cur, slices.Clone(j.builds), j.patchDir, j.looseDir
	j.mu.Unlock()
	switch {
	case running:
		imgui.TextUnformatted(fmt.Sprintf("%v Downloading from %v ...", fnt.I.HourglassEmpty, cur))
	case failed != "":
		imutils.TextError(errors.New(failed))
	case done:
		imgui.TextUnformatted(fnt.I.CheckCircle + " Done.")
		if looseDir != "" {
			imgui.SameLine()
			if imgui.Button(fnt.I.FolderOpen + " Open the plain archive in Filediver") {
				a.companionOpenFolder(looseDir)
			}
			imgui.SetItemTooltip("Open the written archive as a game folder: just the downloaded files (and what they use), from every build.")
		}
		if len(builds) > 0 {
			if w.openBuild == "" || !slices.Contains(builds, w.openBuild) {
				w.openBuild = builds[len(builds)-1]
			}
			imgui.SameLine()
			if imgui.Button(fnt.I.FolderOpen + " Open the download folder at build") {
				a.companionOpenStore(w.openBuild)
			}
			imgui.SetItemTooltip("Browse the download folder as a game version archive, at one build.\nOnly the files downloaded for that build can be opened; the rest of the build is not there.")
			if len(builds) > 1 {
				imgui.SameLine()
				imgui.SetNextItemWidth(imutils.S(150))
				if imgui.BeginCombo("##copenbuild", w.openBuild) {
					for _, b := range builds {
						if imgui.SelectableBoolV(b, b == w.openBuild, 0, imgui.NewVec2(0, 0)) {
							w.openBuild = b
						}
					}
					imgui.EndCombo()
				}
			} else {
				imgui.SameLine()
				imgui.TextUnformatted(w.openBuild)
			}
		}
		if patchDir != "" {
			imgui.SameLine()
			if imgui.Button(fnt.I.FolderOpen + " Open patch folder") {
				openPath(patchDir)
			}
		}
	}
	if imgui.BeginChildStrV("##clog", imgui.NewVec2(0, 0), imgui.ChildFlagsBorders, 0) {
		imgui.PushStyleColorVec4(imgui.ColText, grey)
		clip := imgui.NewListClipper()
		clip.Begin(int32(len(lines)))
		for clip.Step() {
			for i := clip.DisplayStart(); i < clip.DisplayEnd(); i++ {
				imgui.TextUnformatted(lines[i])
			}
		}
		clip.Destroy()
		imgui.PopStyleColor()
		if running && imgui.ScrollY() >= imgui.ScrollMaxY()-5 {
			imgui.SetScrollHereYV(1)
		}
	}
	imgui.EndChild()
}

// companionLooseLayout gives a plain archive written by an older patch
// exporter (archive files right in dir) the game folder layout Filediver opens:
// dir\data\<archive files> and an empty dir\data\game.
func companionLooseLayout(dir string) error {
	data := filepath.Join(dir, "data")
	if _, err := os.Stat(filepath.Join(data, "game")); err == nil {
		return nil // written that way already
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(data, "game"), 0777); err != nil {
		return err
	}
	for _, e := range ents {
		if e.Type().IsRegular() {
			if err := os.Rename(filepath.Join(dir, e.Name()), filepath.Join(data, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// companionOpenFolder makes a written plain archive (a game folder layout) Filediver's game data.
func (a *guiApp) companionOpenFolder(dir string) {
	a.extractorConfig.Gamedir = dir
	a.extractorConfig.Build = ""
	if err := a.extractorConfig.Save(a.extractorConfigPath); err != nil {
		a.showErrorPopup(err)
	}
	a.gameData = nil
	a.gameDataLoad.GoLoadGameData(a.ctx, a.extractorConfig.Gamedir, a.extractorConfig.Build, a.cacheDir)
}

// companionOpenStore makes the download folder Filediver's game data, at build.
func (a *guiApp) companionOpenStore(build string) {
	store, err := filepath.Abs(a.companion.settings.Store)
	if err != nil {
		a.showErrorPopup(err)
		return
	}
	a.extractorConfig.Gamedir = store
	a.extractorConfig.Build = build
	if err := a.extractorConfig.Save(a.extractorConfigPath); err != nil {
		a.showErrorPopup(err)
	}
	a.gameData = nil
	a.gameDataLoad.GoLoadGameData(a.ctx, a.extractorConfig.Gamedir, a.extractorConfig.Build, a.cacheDir)
}
