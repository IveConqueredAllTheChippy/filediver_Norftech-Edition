//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command gridharness renders every unit of a game folder or archived build
// with the Model Grid's renderer and reports drawn / EMPTY (frame shows only
// the background) / no preview per unit. Offline check, needs a display
// (Xvfb works). Build with -tags gridharness.
//
//	gridharness -dir <game dir or archive> [-build label] [-out pngdir] [-only hash,hash]
package main

import (
	"bytes"
	"cmp"
	"context"
	"flag"
	"fmt"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor/vehicle_scene"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/modkit"
	"github.com/xypwn/filediver/stingray"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/stingray/unit"
)

func main() {
	dir := flag.String("dir", "", "game directory or version archive")
	build := flag.String("build", "", "archived build label")
	out := flag.String("out", "", "folder for the tile pictures (optional)")
	only := flag.String("only", "", "comma-separated unit hashes (default: all units)")
	assemblies := flag.String("assemblies", "", "comma-separated entity paths: render their Kit Assembler assemblies instead")
	light := flag.Bool("light", false, "archive only: open just the data folder and hash names (no armour kits)")
	classify := flag.Bool("classify", false, "no rendering: probe every unit (Model Grid tabs: level / no view reason / figures) and print CLASS rows")
	match := flag.String("match", "", "only units whose name contains this text")
	measure := flag.Bool("measure", false, "no rendering: measure every unit (Model Grid size figures) and list size mismatches")
	part := flag.String("part", "", "i/n: only the i-th of n equal slices of the unit list (0-based), for short-lived shells")
	size := flag.Int("size", 0, "tile render size in pixels (default: the Model Grid's 192)")
	kits := flag.String("kits", "", "render armour kits with the kit renderer: comma-separated kit ids, or a kit type (armor, helmet, cape) for all kits of that type; -out gets <id>.png")
	kitMax := flag.Int("kitmax", 0, "with -kits <type>: at most this many kits")
	armorSet := flag.Int64("armorset", 0, "render this kit's set as the Kit Assembler's Assemble in Preview does (-out gets armorset-<id>.png)")
	kitSet := flag.String("kitset", "", "render kits assembled together as the Kit Assembler does (cape included): comma-separated kit ids; ;-separated for several pictures. A kit id prefixed with c is the cape kit that colours the cape (FORK.md 98-99)")
	look := flag.String("look", "Classic", "viewport lighting preset (Studio, Bright, Sunset, Dark, Classic). EMPTY detection needs Classic's flat grey")
	glass := flag.Bool("glass", false, "turn on the see-through glass pass")
	glassFX := flag.Bool("glassfx", true, "with -glass: blend effect materials (water, smoke, glow) too")
	glassOpacity := flag.Float64("glassopacity", 0, "with -glass: glass opacity 0.05-0.95 (0 = default 0.35)")
	masks := flag.String("masks", "", "visibility-mask tiles to draw: all, or comma-separated tile numbers (default: the unit's defaults)")
	clip := flag.String("clip", "", "with -assemblies: play this clip (path) on the base")
	clipAt := flag.Float64("at", 0, "with -clip: seconds into the clip")
	prime := flag.Bool("prime", true, "with -clip: sample the base before the frame (as later frames of the preview do)")
	riderOn := flag.String("rider", "", "unit path: draw it, seat a diver on its first seat (as the Animations window does), draw again; -out gets <name>-before/-after.png and the draw-state diff is printed")
	yaw := flag.Float64("yaw", 0, "with -rider: turn the camera by this many degrees")
	noSeat := flag.Bool("noseat", false, "with -rider: play the unit's clip only, no diver")
	files := flag.String("files", "", "render these non-unit types as Model Grid tiles instead (comma-separated: level, prefab, speedtree)")
	twoFrames := flag.Bool("twoframes", false, "with -clip: draw the clip's start first, then the frame at -at (as the interactive preview's later frames)")
	noSurface := flag.Bool("nosurface", false, "draw the surface families (FORK.md 163) with the old plain fallback, for before/after pictures")
	noPacked := flag.Bool("nopacked", false, "draw the packed PBR families (FORK.md 113) with the old plain fallback, for before/after pictures")
	cacheDir := flag.String("cachedir", "", "full load (no -light): use this cache folder, as the GUI does (archived builds get their own, FORK.md 118)")
	openTime := flag.Bool("opentime", false, "only open the game data, print how long it took (OPEN line) and exit")
	animScan := flag.Bool("animscan", false, "no rendering: play every unit's state machine clips on its meshes on the CPU and print how far mesh edges stretch (ANIMUNIT / ANIM lines, FORK.md 121)")
	animNoFix := flag.Bool("nofix", false, "with -animscan: score the drawing without the FORK 119 fixes (no guessed skins, no sibling retarget), to calibrate")
	flag.BoolVar(&previews.AnimScanWhy, "why", false, "with -animscan: say between which bones each clip tears (WHY lines)")
	animUsers := flag.Int("users", 2, "with -animscan: play each clip on at most this many of the units that play it (state machine users, else the unit of its folder, as the Animations window's Play on list)")
	animSamples := flag.Int("samples", 9, "with -animscan: sample times per clip")
	smCheckFlag := flag.Bool("smcheck", false, "no rendering: export every state machine to JSON and Blender drivers, print the failures")
	texProbeFlag := flag.Bool("texprobe", false, "no rendering: with -only, print each material texture's format and channel min/mean/max (TEX lines)")
	matSurvey := flag.Bool("matsurvey", false, "no rendering: list the material families (base shaders) the preview draws with its plain fallback, by how many units use them (FORK.md 95 sweep)")
	flag.StringVar(&previews.HarnessBakeDir, "bake", "", "also bake the textures of each kit or unit (colour, normal, AO/roughness/metal, glow) into <dir>/<id>")
	flag.BoolVar(&previews.HarnessBakeFlip, "bakeflip", false, "with -bake: bake the back of the faces (capes: the outside)")
	skinTone := flag.Int("skintone", 0, "skin tone of armour with bare skin, 0 = the default (FORK.md 138)")
	biome := flag.String("biome", "", "with -files level: show the levels for this biome instead of their default (FORK.md 152)")
	destroyed := flag.Bool("destroyed", false, "with -files level,prefab: show things destroyed instead of intact (FORK.md 151)")
	sceneInfo := flag.Bool("sceneinfo", false, "with -files level,prefab: print each scene's layers and what was left out")
	helpers := flag.Bool("markers", false, "with -files level,prefab: also draw the helper units (FORK.md 156)")
	focus := flag.String("focus", "", "with -files level,prefab: text[:n[:metres:yaw:pitch]]: look at the nth thing whose unit or material name holds the text")
	missionFlag := flag.String("mission", "", "draw a sample mission instead: planet:seed:size, e.g. planet_forest_moor_base:1:256 (FORK.md 260)")
	modFile := flag.String("mod", "", "lay this mod over the game's files (FORK.md 290); without -only, the mod's units are drawn")
	flag.Parse()
	previews.SetSceneDefaults(*biome, *destroyed)
	previews.SetSceneHelpers(*helpers)
	if *focus != "" {
		text, rest, _ := strings.Cut(*focus, ":")
		n, metres, yaw, pitch := 0, float32(6), float32(-0.8), float32(-0.5)
		fmt.Sscanf(rest, "%d:%f:%f:%f", &n, &metres, &yaw, &pitch)
		previews.SetHarnessFocus(text, n, metres, yaw, pitch)
	}
	if *out != "" {
		if err := os.MkdirAll(*out, 0o777); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	preview_mats.HarnessNoSurface = *noSurface
	preview_mats.HarnessNoPacked = *noPacked
	previews.SetHarnessMasks(*masks)
	previews.SetViewportLook(*look)
	previews.SetViewportSeeThrough(*glass)
	previews.SetViewportSeeThroughEffects(*glassFX)
	previews.SetViewportGlassOpacity(float32(*glassOpacity))
	previews.HarnessRenderSize = int32(*size)

	var a *app.App
	var err error
	if *light {
		// Only the data folder and the hash names: fast enough for short-lived shells.
		dd, _, err := app.OpenDataSource(context.Background(), *dir, *build)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if dd.IsHD1 {
			app.Load.Quick = true
			a, err = app.OpenGameData(dd, hashes.ParseHashes(hashes.Hashes), hashes.ParseHashes(hashes.ThinHashes),
				stingray_strings.LanguageFriendlyNameToHash["English (US)"])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		} else {
			a = &app.App{DataDir: dd, Hashes: hashes.NameMap(), ThinHashes: hashes.ThinNameMap()}
		}
	} else {
		openStart := time.Now()
		a, _, err = app.OpenGameSource(context.Background(), *dir, *build,
			hashes.ParseHashes(hashes.Hashes), hashes.ParseHashes(hashes.ThinHashes),
			stingray_strings.LanguageFriendlyNameToHash["English (US)"],
			func(string, int, int) {}, *cacheDir != "", *cacheDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if *openTime {
			fmt.Printf("OPEN\t%v\t%d files\t%d with metadata\t%v\n", *build, len(a.DataDir.Files), len(a.Metadata), time.Since(openStart).Round(time.Millisecond))
			os.Exit(0)
		}
	}
	var units []stingray.Hash
	if *modFile != "" {
		m, err := modkit.Open(*modFile, modkit.OpenOptions{})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer m.Close()
		as, err := a.LayMod(m.View(m.Default()))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, id := range a.DataDir.Archives[as] {
			if *only == "" && id.Type == stingray.Sum("unit") {
				units = append(units, id.Name)
			}
		}
	}
	if *only != "" {
		for _, s := range strings.Split(*only, ",") {
			h, err := stingray.ParseHash(s)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			units = append(units, h)
		}
	} else if *modFile == "" {
		for id := range a.DataDir.Files {
			if id.Type == stingray.Sum("unit") {
				units = append(units, id.Name)
			}
		}
		slices.SortFunc(units, stingray.Hash.Cmp)
	}

	if *match != "" {
		units = slices.DeleteFunc(units, func(h stingray.Hash) bool { return !strings.Contains(a.LookupHash(h), *match) })
	}
	if *part != "" {
		var i, n int
		if _, err := fmt.Sscanf(*part, "%d/%d", &i, &n); err != nil || n <= 0 || i < 0 || i >= n {
			fmt.Fprintln(os.Stderr, "bad -part, want i/n")
			os.Exit(1)
		}
		units = units[len(units)*i/n : len(units)*(i+1)/n]
	}
	getResource := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		data, err := a.DataDir.Read(id, typ)
		if err == stingray.ErrFileNotExist || err == stingray.ErrFileDataTypeNotExist {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		return data, true, nil
	}
	if *smCheckFlag {
		var ids []stingray.FileID
		for id := range a.DataDir.Files {
			if id.Type == stingray.Sum("state_machine") {
				ids = append(ids, id)
			}
		}
		smCheck(ids, getResource, a.LookupHash)
		os.Exit(0)
	}
	if *animScan {
		if *animNoFix {
			unit.GuessUnmappedSkins = false
			previews.AnimScanNoRetarget = true
		}
		start := time.Now()
		// clip first (FORK.md 121): every animation file of the build is played on the units
		// that play it, so a clip no state machine lists is still tested
		byClip := map[stingray.Hash][]stingray.Hash{}
		var allUnits []stingray.Hash
		for id := range a.DataDir.Files {
			if id.Type == stingray.Sum("unit") {
				allUnits = append(allUnits, id.Name)
			}
		}
		slices.SortFunc(allUnits, stingray.Hash.Cmp)
		for _, u := range allUnits {
			data, ok, err := getResource(stingray.NewFileID(u, stingray.Sum("unit")), stingray.DataMain)
			if err != nil || !ok {
				continue
			}
			info, err := unit.LoadInfo(bytes.NewReader(data))
			if err != nil || info.BonesHash.Value == 0 {
				continue
			}
			for _, c := range previews.StateMachineClips(info.StateMachine, getResource) {
				byClip[c] = append(byClip[c], u)
			}
		}
		var clips []stingray.Hash
		for id := range a.DataDir.Files {
			if id.Type == stingray.Sum("animation") && (*match == "" || strings.Contains(a.LookupHash(id.Name), *match) || slices.ContainsFunc(byClip[id.Name], func(u stingray.Hash) bool { return strings.Contains(a.LookupHash(u), *match) })) {
				clips = append(clips, id.Name)
			}
		}
		slices.SortFunc(clips, stingray.Hash.Cmp)
		if *part != "" {
			var i, n int
			fmt.Sscanf(*part, "%d/%d", &i, &n)
			clips = clips[len(clips)*i/n : len(clips)*(i+1)/n]
		}
		byUnit := map[stingray.Hash][]stingray.Hash{}
		noUser := 0
		for _, c := range clips {
			users := slices.Clone(byClip[c])
			if g := folderUnit(a.LookupHash(c), a.DataDir); g.Value != 0 {
				if i := slices.Index(users, g); i > 0 {
					users[0], users[i] = users[i], users[0]
				} else if i < 0 {
					users = append([]stingray.Hash{g}, users...)
				}
			}
			if len(users) == 0 {
				noUser++
				fmt.Printf("NOUSER\t%v\n", a.LookupHash(c))
				continue
			}
			for _, u := range users[:min(len(users), max(*animUsers, 1))] {
				byUnit[u] = append(byUnit[u], c)
			}
		}
		units = units[:0]
		for u := range byUnit {
			units = append(units, u)
		}
		slices.SortFunc(units, stingray.Hash.Cmp)
		fmt.Printf("ANIMPLAN\t%d clips\t%d without a unit\t%d units\n", len(clips), noUser, len(units))
		scanned, bad := 0, 0
		for _, id := range units {
			r := previews.ScanUnitAnimations(id, getResource, a.LookupHash, a.LookupThinHash, *animSamples, byUnit[id])
			if r.Err != "" {
				continue
			}
			scanned++
			worst, worstStreaks, broken := 0.0, 0, 0
			for _, c := range r.Clips {
				worst = max(worst, c.Stretched)
				worstStreaks = max(worstStreaks, c.Streaks)
				if c.Torn() {
					broken++
				}
				fmt.Printf("ANIM\t%v\t%v\t%.5f\t%.2f\t%.3f\t%.2f\t%d/%d\t%v\t%v\t%v\t%s\t%d\t%v\t%v\t%d\t%d\n", a.LookupHash(id), a.LookupHash(c.Clip), c.Stretched, c.MaxRatio, c.Growth, c.At, c.Tracks, c.Bones, c.Retarget, c.Additive, c.NaN, c.Err, c.Streaks, c.Extra, c.Verdict(), c.KeySpaced, c.Long)
				for _, w := range c.Why {
					fmt.Printf("WHY\t%v\t%v\t%v\n", a.LookupHash(id), a.LookupHash(c.Clip), w)
				}
			}
			if broken > 0 {
				bad++
			}
			fmt.Printf("ANIMUNIT\t%v\t%v\tmeshes %d\tverts %d\tclips %d\tworst %.4f\tmapless %v\ttrack mismatch %d\tstreaks %d\ttorn %d\n", id, a.LookupHash(id), r.Meshes, r.Vertices, len(r.Clips), worst, r.MaplessSkin, r.TrackMismatch, worstStreaks, broken)
		}
		fmt.Printf("ANIMSCANNED\t%d units\t%d with a torn clip\t%v\n", scanned, bad, time.Since(start).Round(time.Millisecond))
		os.Exit(0)
	}
	if *texProbeFlag {
		texProbe(units, getResource, a.LookupHash, a.LookupThinHash)
		os.Exit(0)
	}
	if *matSurvey {
		materialSurvey(units, getResource, a.LookupHash, a.LookupThinHash)
		os.Exit(0)
	}
	if *classify {
		start := time.Now()
		counts := map[string]int{}
		pr := previews.UnitProber{GetResource: getResource, LookupThinHash: a.LookupThinHash}
		for _, id := range units {
			p := pr.Probe(id)
			key := p.NoView
			if key == "" {
				key = "draws"
				if p.Terrain {
					key = "terrain"
				}
			}
			counts[key]++
			fmt.Printf("CLASS\t%v\t%v\t%v\t%v\t%q\n", id, a.LookupHash(id), key, p, p.Detail)
			if os.Getenv("CLASSIFY_MESHES") != "" {
				fmt.Print(previews.DescribeUnitMeshes(id, getResource, a.LookupThinHash))
			}
		}
		fmt.Printf("CLASSIFIED\t%d units\t%v\t%v\n", len(units), counts, time.Since(start).Round(time.Millisecond))
		os.Exit(0)
	}
	if *measure {
		start := time.Now()
		n, bad := 0, 0
		for _, id := range units {
			st := previews.MeasureUnit(id, getResource, a.LookupThinHash, true)
			if st.Err != nil {
				continue
			}
			n++
			if st.SizeMismatch {
				bad++
				fmt.Printf("MISMATCH\t%v\t%v\t%.2f\theader %.2f\tx%.1f\n", id, a.LookupHash(id), st.Extent, st.HeaderExtent, st.HeaderExtent/max(st.Extent, 1e-6))
			}
		}
		fmt.Printf("MEASURED\t%d units\t%d size mismatches\t%v\n", n, bad, time.Since(start).Round(time.Millisecond))
		os.Exit(0)
	}
	var th *previews.UnitThumbnails
	next := 0
	counts := map[string]int{}
	err = imgui_wrapper.Main("grid harness", imgui_wrapper.Options{
		WindowSize: imgui.NewVec2(320, 240),
		OnPreDraw: func(state *imgui_wrapper.State) error {
			if th == nil {
				cfg := appconfig.Config{}
				var err error
				th, err = previews.NewUnitThumbnails(getResource, func(id stingray.FileID) stingray.FileID { return id },
					common.ExtractorArmorParameters{ArmorSets: a.ArmorSets, SelectedArchives: func() []stingray.Hash { return nil }}, a.LookupHash, a.LookupThinHash, &cfg)
				if err != nil {
					return err
				}
				th.HarnessSetSkinTone(*skinTone)
				vars := a.EntityVarMapping
				if vars == nil {
					vars = app.LoadEntityVariableMappings(a.DataDir)
				}
				th.SetPlanets(previews.ExtractorPlanetParameters{EntityVars: vars})
				if sky := os.Getenv("HARNESS_SKY"); sky != "" { // a sky's name, and maybe ":" and a planet model's path
					name, planet, _ := strings.Cut(sky, ":")
					th.HarnessSky(name, stingray.Sum(planet))
					if v, err := strconv.ParseFloat(os.Getenv("HARNESS_PITCH"), 32); err == nil {
						th.Pitch = float32(v)
					}
				}
			}
			if *armorSet != 0 {
				pix, size, err := th.HarnessRenderArmorSet(uint32(*armorSet), *match)
				fmt.Printf("ARMORSET\t%v\terr %v\n", *armorSet, err)
				if err == nil && *out != "" {
					img := &image.RGBA{Pix: pix, Stride: size * 4, Rect: image.Rect(0, 0, size, size)}
					mustWritePNG(filepath.Join(*out, fmt.Sprintf("armorset-%d%s.png", *armorSet, strings.ReplaceAll(*match, "/", "_"))), img)
				}
				os.Exit(0)
			}
			if *kitSet != "" {
				renderKitSets(th, *kitSet, *out)
				os.Exit(0)
			} else if *kits != "" {
				renderKits(th, *kits, *kitMax, *out)
				os.Exit(0)
			}
			if *riderOn != "" {
				th.Yaw += float32(*yaw * math.Pi / 180)
				u := stingray.Sum(*riderOn)
				if h, err := stingray.ParseHash(*riderOn); err == nil && strings.HasPrefix(*riderOn, "0x") {
					u = h
				}
				if *noSeat && *clip != "" {
					// any unit, no seats needed: play clip (path or 0x hash) on it, paused at -at
					c := stingray.Sum(*clip)
					if h, err := stingray.ParseHash(*clip); err == nil && strings.HasPrefix(*clip, "0x") {
						c = h
					}
					before, after, size, _, err := th.HarnessRenderRider(u, vehicle_scene.AvatarOf(a.DataDir.Read), stingray.ThinHash{}, "", c, stingray.Hash{}, float32(*clipAt), false, stingray.ThinHash{}, 0)
					fmt.Printf("UNITCLIP\t%v\t%v\tat %.3f\terr %v\tbefore %d px\tafter %d px\n", *riderOn, *clip, *clipAt, err, nonBackground(before), nonBackground(after))
					if *out != "" && after != nil {
						img := &image.RGBA{Pix: after, Stride: size * 4, Rect: image.Rect(0, 0, size, size)}
						mustWritePNG(filepath.Join(*out, fmt.Sprintf("%s-%s-%.2f.png", strings.ReplaceAll(*riderOn, "/", "_"), filepath.Base(*clip), *clipAt)), img)
					}
					os.Exit(0)
				}
				info, err := vehicle_scene.Inspect(a.DataDir.Read, a.LookupHash, a.LookupThinHash, u)
				if err != nil || len(info.Seats) == 0 {
					fmt.Printf("RIDER\t%v\tno seats (%v)\n", *riderOn, err)
					os.Exit(1)
				}
				s := info.Seats[0]
				var unitClip, riderClip stingray.Hash
				var slide float32
				if *clip != "" {
					for _, c := range info.DiverClips {
						if c.Event == *clip || strings.HasSuffix(a.LookupHash(c.Anim), *clip) {
							riderClip = c.Anim
							if len(c.Seats) > 0 {
								s = info.Seats[c.Seats[0]]
							}
							unitClip = c.With
							if s.Door.Value != 0 {
								slide = c.Slide
							}
						}
					}
					for _, c := range info.VehicleClips {
						l := c.Label
						if i := strings.LastIndex(l, "/"); i >= 0 {
							l = l[i+1:]
						}
						if strings.HasSuffix(*clip, "_"+l) || l == *clip {
							unitClip = c.Anim
						}
					}
					for _, c := range info.DiverClips {
						fmt.Printf("DIVERCLIP\t%q\t%q\t%v\n", c.Event, a.LookupHash(c.Anim), c.Seats)
					}
					for _, c := range info.VehicleClips {
						fmt.Printf("UNITCLIP\t%q\t%q\n", c.Label, a.LookupHash(c.Anim))
					}
					fmt.Printf("RIDERCLIP\tunit %v %q\tdiver %v %q\tseat %v\n", unitClip, a.LookupHash(unitClip), riderClip, a.LookupHash(riderClip), s.Name)
				}
				before, after, size, diff, err := th.HarnessRenderRider(u, info.Avatar, s.Node, s.Name, unitClip, riderClip, float32(*clipAt), !*noSeat, s.Door, slide)
				fmt.Printf("RIDER\t%v\tseat %v\terr %v\tbefore %d px\tafter %d px\n%s", *riderOn, s.Name, err, nonBackground(before), nonBackground(after), diff)
				if *out != "" {
					for name, pix := range map[string][]byte{"before": before, "after": after} {
						if pix == nil {
							continue
						}
						img := &image.RGBA{Pix: pix, Stride: size * 4, Rect: image.Rect(0, 0, size, size)}
						mustWritePNG(filepath.Join(*out, strings.ReplaceAll(*riderOn, "/", "_")+"-"+name+".png"), img)
					}
				}
				os.Exit(0)
			}
			if *missionFlag != "" {
				if err := renderMission(th, a, *missionFlag, *out, *sceneInfo); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				os.Exit(0)
			}
			if *files != "" {
				renderFiles(th, a, *files, *match, *out, *sceneInfo)
				os.Exit(0)
			}
			if *assemblies != "" {
				all, err := previews.MountAssemblies(a.LookupHash, a.LookupThinHash)
				if err != nil {
					return err
				}
				if a.DataDir.IsHD1 {
					all = previews.HD1Assemblies(a.HD1Assemblies)
				}
				if *assemblies == "all" {
					*assemblies = ""
					for _, m := range all {
						*assemblies += "," + m.Name
					}
					*assemblies = strings.TrimPrefix(*assemblies, ",")
				}
				for _, name := range strings.Split(*assemblies, ",") {
					i := slices.IndexFunc(all, func(m previews.MountAssembly) bool { return m.Name == name })
					if i < 0 {
						fmt.Printf("ASSEMBLY\t%v\tnot found\n", name)
						continue
					}
					asm := all[i]
					var pix []byte
					var size int
					var res previews.AssemblyResult
					if *clip != "" {
						pix, size, res, err = th.HarnessRenderAssemblyClip(asm.Entity, asm.Parts, stingray.Sum(*clip), float32(*clipAt), *prime, *twoFrames)
					} else {
						pix, size, res, err = th.HarnessRenderAssembly(asm.Entity, asm.Parts)
					}
					fmt.Printf("ASSEMBLY\t%v\t%d parts\tloaded %v\tnode found %v\terr %v\trender err %v\t%d px\n", name, len(asm.Parts), res.Loaded, res.NodeFound, res.FirstError, err, nonBackground(pix))
					if err == nil && *out != "" {
						img := &image.RGBA{Pix: pix, Stride: size * 4, Rect: image.Rect(0, 0, size, size)}
						mustWritePNG(filepath.Join(*out, strings.ReplaceAll(name, "/", "_")+".png"), img)
					}
				}
				os.Exit(0)
			}
			for k := 0; k < 4 && next < len(units); k++ {
				id := units[next]
				next++
				fb := previews.MaskListFallbacks()
				pix, size, err := th.HarnessRender(id)
				if previews.MaskListFallbacks() != fb {
					fmt.Printf("MASKFIT\t%v\t%v\n", id, a.LookupHash(id))
				}
				kind, detail := "drawn", ""
				if err != nil {
					kind, detail = "no preview", err.Error()
				} else {
					n := nonBackground(pix)
					if n == 0 {
						kind = "EMPTY"
					}
					detail = fmt.Sprintf("%d px white %d%%", n, whitePct(pix))
					if *out != "" {
						img := &image.RGBA{Pix: pix, Stride: size * 4, Rect: image.Rect(0, 0, size, size)}
						mustWritePNG(filepath.Join(*out, id.String()+".png"), img)
					}
				}
				if os.Getenv("HARNESS_MESHES") != "" {
					fmt.Print(th.HarnessMeshList(id))
				}
				if os.Getenv("HARNESS_UDIMS") != "" {
					fmt.Print(th.HarnessUDIMs(id))
				}
				if os.Getenv("HARNESS_MATS") != "" {
					fmt.Print(th.HarnessMaterials(id))
				}
				if d := os.Getenv("HARNESS_DESCRIBE"); d == "all" || kind != "drawn" && d != "" {
					fmt.Print(th.HarnessDescribe(id))
				}
				counts[kind]++
				measureStart := time.Now()
				st := previews.MeasureUnit(id, getResource, a.LookupThinHash, true)
				measureTime := time.Since(measureStart)
				fmt.Printf("RESULT\t%v\t%v\t%v\t%v\t%v\t%v\t%.2f\t%v\theader %.2f mismatch=%v measure %v\n", id, kind, a.LookupHash(id), detail, st.Triangles, st.AllTriangles, st.Extent, st.Err, st.HeaderExtent, st.SizeMismatch, measureTime.Round(time.Millisecond))
			}
			if next >= len(units) {
				fmt.Printf("SUMMARY\t%v units\t%v\n", len(units), counts)
				os.Exit(0)
			}
			return nil
		},
		OnDraw: func(state *imgui_wrapper.State) {},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// nonBackground counts pixels that differ from the clear colour (0.2 grey = 51).
func nonBackground(pix []byte) int {
	n := 0
	for i := 0; i+3 < len(pix); i += 4 {
		if d(pix[i]) > 3 || d(pix[i+1]) > 3 || d(pix[i+2]) > 3 {
			n++
		}
	}
	return n
}

func d(v byte) int {
	if int(v) > 51 {
		return int(v) - 51
	}
	return 51 - int(v)
}

// whitePct: share of drawn pixels that are bright and colourless (an unpainted look).
func whitePct(pix []byte) int {
	n, w := 0, 0
	for i := 0; i+3 < len(pix); i += 4 {
		r, g, b := int(pix[i]), int(pix[i+1]), int(pix[i+2])
		if d(pix[i]) <= 3 && d(pix[i+1]) <= 3 && d(pix[i+2]) <= 3 {
			continue
		}
		n++
		mx, mn := max(r, g, b), min(r, g, b)
		if mn > 170 && mx-mn < 20 {
			w++
		}
	}
	if n == 0 {
		return 0
	}
	return w * 100 / n
}

// renderKits renders armour kits like the kit batch export (FILEDIVER_RENDER_KITS), same angles.
func renderKits(th *previews.UnitThumbnails, sel string, maxN int, out string) {
	want := map[uint32]bool{}
	typ := ""
	for _, s := range strings.Split(sel, ",") {
		if v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32); err == nil {
			want[uint32(v)] = true
		} else {
			typ = strings.ToLower(strings.TrimSpace(s))
		}
	}
	all := th.Kits()
	slices.SortFunc(all, func(x, y datalib.ArmorSet) int { return cmp.Compare(x.Id.Value, y.Id.Value) })
	n := 0
	for _, k := range all {
		if !want[k.Id.Value] && (typ == "" || !strings.Contains(strings.ToLower(k.Type.String()), typ)) {
			continue
		}
		if maxN > 0 && n >= maxN {
			break
		}
		n++
		size := 384
		w, h := size, size*3/2
		yaw, pitch := float32(math.Pi+0.45), float32(-0.08)
		switch k.Type {
		case datalib.KitHelmet:
			h = size
			yaw, pitch = float32(math.Pi+0.5), float32(-0.1)
		case datalib.KitCape:
			yaw, pitch = float32(0.4), float32(-0.05)
		}
		start := time.Now()
		img, err := th.RenderKit(k.Id.Value, w, h, 2, yaw, pitch, false)
		fmt.Printf("KIT\t%v\t%v\t%q\terr %v\t%v\n", k.Id.Value, k.Type, k.Name, err, time.Since(start).Round(time.Millisecond))
		if err == nil && out != "" {
			mustWritePNG(filepath.Join(out, fmt.Sprintf("%d.png", k.Id.Value)), img)
		}
	}
}

// renderKitSets renders assemblies of kits (gridharness -kitset), from behind so the cape shows.
func renderKitSets(th *previews.UnitThumbnails, sel, out string) {
	for _, one := range strings.Split(sel, ";") {
		var ids []uint32
		var cape uint32
		for _, f := range strings.Split(one, ",") {
			f = strings.TrimSpace(f)
			isCape := strings.HasPrefix(f, "c")
			v, err := strconv.ParseUint(strings.TrimPrefix(f, "c"), 10, 32)
			if err != nil {
				fmt.Fprintln(os.Stderr, "bad kit id", f)
				os.Exit(2)
			}
			if isCape {
				cape = uint32(v)
			} else {
				ids = append(ids, uint32(v))
			}
		}
		name := strings.NewReplacer(",", "_", " ", "").Replace(one)
		for _, view := range []struct {
			tag      string
			yaw, pit float32
		}{{"back", 0.35, -0.08}, {"front", float32(math.Pi + 0.45), -0.08}} {
			start := time.Now()
			img, err := th.RenderAssembly(ids, cape, 384, 576, 2, view.yaw, view.pit, false)
			fmt.Printf("KITSET\t%v\t%v\terr %v\t%v\n", one, view.tag, err, time.Since(start).Round(time.Millisecond))
			if err == nil && out != "" {
				mustWritePNG(filepath.Join(out, name+"-"+view.tag+".png"), img)
			}
		}
	}
}

// mustWritePNG writes img as a PNG file; a failure ends the harness, since -out was asked for.
func mustWritePNG(path string, img image.Image) {
	err := func() error {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}()
	if err != nil {
		fmt.Fprintln(os.Stderr, "writing", path+":", err)
		os.Exit(1)
	}
}

// renderFiles renders every file of the given types (levels, prefabs, SpeedTree
// plants) as the Model Grid's non-unit tabs do, and prints a RESULT row each.
func renderFiles(th *previews.UnitThumbnails, a *app.App, types, match, out string, sceneInfo bool) {
	want := map[stingray.Hash]bool{}
	for _, t := range strings.Split(types, ",") {
		want[stingray.Sum(strings.TrimSpace(t))] = true
	}
	var ids []stingray.FileID
	for id := range a.DataDir.Files {
		if want[id.Type] && (match == "" || strings.Contains(a.LookupHash(id.Name), match)) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(x, y stingray.FileID) int { return x.Cmp(y) })
	byTile := map[stingray.Hash]stingray.FileID{}
	for _, id := range ids {
		byTile[stingray.Hash{Value: id.Name.Value ^ id.Type.Value}] = id
	}
	th.TileLoad = func(tile stingray.Hash) func(pv *previews.UnitPreviewState) error {
		id, ok := byTile[tile]
		if !ok {
			return nil
		}
		return func(pv *previews.UnitPreviewState) error {
			main, err := a.DataDir.Read(id, stingray.DataMain)
			if err != nil {
				return err
			}
			if sceneInfo {
				defer func() { fmt.Print(pv.SceneInfo()) }()
			}
			switch id.Type {
			case stingray.Sum("level"):
				return pv.LoadLevel(id.Name, main, nil)
			case stingray.Sum("prefab"):
				return pv.LoadPrefab(id.Name, main, nil)
			case stingray.Sum("speedtree"):
				gpu, _ := a.DataDir.Read(id, stingray.DataGPU)
				return pv.LoadSpeedtree(id.Name, main, gpu, a.ThinHashes, nil)
			}
			return fmt.Errorf("type not handled")
		}
	}
	counts := map[string]int{}
	for _, id := range ids {
		start := time.Now()
		pix, size, err := th.HarnessRenderTile(stingray.Hash{Value: id.Name.Value ^ id.Type.Value})
		kind, detail := "drawn", ""
		if err != nil {
			kind, detail = "no preview", err.Error()
		} else {
			n := nonBackground(pix)
			if n == 0 {
				kind = "EMPTY"
			}
			detail = fmt.Sprintf("%d px", n)
			if out != "" {
				img := &image.RGBA{Pix: pix, Stride: size * 4, Rect: image.Rect(0, 0, size, size)}
				mustWritePNG(filepath.Join(out, strings.ReplaceAll(a.LookupHash(id.Name), "/", "_")+"."+a.LookupHash(id.Type)+".png"), img)
			}
		}
		counts[kind]++
		fmt.Printf("RESULT\t%v\t%v\t%v.%v\t%v\t%v\n", id.Name, kind, a.LookupHash(id.Name), a.LookupHash(id.Type), detail, time.Since(start).Round(time.Millisecond))
	}
	fmt.Printf("SUMMARY\t%v files\t%v\n", len(ids), counts)
}

// folderUnit is the unit an animation's folder belongs to, as the Animations window guesses
// it: <dir>/<last folder name>.unit for a clip under <dir>/animation...; zero if none.
func folderUnit(clipPath string, dd *stingray.DataDir) stingray.Hash {
	p := strings.ToLower(strings.ReplaceAll(clipPath, "\\", "/"))
	i := strings.Index(p, "/animation")
	if i <= 0 {
		return stingray.Hash{}
	}
	dir := p[:i+1]
	j := strings.LastIndex(dir[:len(dir)-1], "/")
	if j < 0 {
		return stingray.Hash{}
	}
	cand := stingray.Sum(dir + dir[j+1:len(dir)-1])
	if _, ok := dd.Files[stingray.NewFileID(cand, stingray.Sum("unit"))]; ok {
		return cand
	}
	if strings.HasPrefix(dir, "content/fac_helldivers/cha_avatar/") {
		return stingray.Sum("content/fac_helldivers/cha_avatar/avatar_helldiver")
	}
	return stingray.Hash{}
}
