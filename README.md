<div align="center">

# Filediver: HD2 tools fork (Norftech Edition)
<img src="appicons/filedivericon-256.png" height=80>

An unofficial Helldivers 2 game asset extractor and viewer, with extra tools for studying the game's
files across builds.

This is a fork of [xypwn/filediver](https://github.com/xypwn/filediver). Everything Filediver does is
still here; the fork adds the tools listed under [What this fork adds](#what-this-fork-adds).
Details of every change, in order: [FORK.md](FORK.md).
</div>

## Download
### Filediver GUI (graphical interface with preview)
![GUI Screenshot](screenshots/gui.png)
- [Download the GUI for Windows (64-bit)](https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition/releases/latest/download/filediver-gui-windows.exe)
- The release zip on the [releases page](https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition/releases/latest)
  holds the GUI and the CLI together, with the licences and FORK.md.

**Simply download and run. It's highly recommended to install all extensions when prompted.**
The GUI checks this fork's releases for updates (never upstream's, which lack the fork's tools) and
offers the Blender helper scripts that belong to it.

<details>
  <summary>Manually installing extensions</summary>

  **Do this if auto-download doesn't work for some reason. BE WARNED THAT IT'S A LOT MORE INVOLVED.**
  
  - In file explorer, paste `%LOCALAPPDATA%\filediver` into the directory bar to open the extension folder; **all future instructions saying to "create a file/folder" will imply to do it in there**
  - Make sure to have file extensions enabled in file explorer
  - Make two folders, called `ffmpeg` and `filediver-scripts`
  - FFmpeg
	- Download https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip
	- Place the `bin` folder in `ffmpeg-master-latest-win64-gpl.zip/ffmpeg-master-latest-win64-gpl` into the `ffmpeg` directory you just created
	- Create a new text file called `ffmpeg_version` (NO EXTENSION). Edit the file with notepad, type in the text `latest` and hit save.
  - Helper scripts
	- Download [scripts_dist](#helper-scripts-scripts_dist)
	- Place the `hd2_accurate_blender_importer` folder in `scripts-dist-windows.zip/scripts_dist` into the `filediver-scripts` directory you just created
	- Create a new text file called `filediver-scripts_version` (NO EXTENSION). Edit the file with notepad, type in the version it came from (`v0.7.74-hd2tools.44`) and hit save.
</details>

### Name guesser add-on (optional)
`filediver-nameguess` is a separate download: `filediver-nameguess-windows.zip` on the same release.
Install it from **Settings > Extensions** in the GUI, or unpack it next to Filediver. Filediver works
without it; it is only needed for **Tools > Name Guesser**.

### Game Stats on its own (hd2stats, optional)
`hd2stats.exe` is the Game Stats window as a small program of its own: every stat of every patch since
launch, compare builds, export patch notes. It is in the release zip and as `hd2stats-windows.zip` on the
same release. It needs no game files for the shipped history; File > Read the Steam install (or a game
folder) adds the stats of the installed build. It shares Filediver's added builds.

### Planets on its own (hd2planets, optional)
`hd2planets.exe` is the Planets window as a small program of its own: Helldivers 2's planets as an
interactive globe (with the ship's holotable, if you like), as flat maps and on the galaxy map. It reads the planets from
your own game folder.

### Filediver CLI (command-line interface)
The CLI is in the release zip. The program is called `filediver.exe` (or just `filediver` on Linux).
See [usage](#usage).

### Helper scripts (scripts_dist)
Needed to export straight to .blend. The fork has its own since v43, because upstream's can't open levels
(about 400 MB to download, Blender's own engine is inside):
- [Windows (64-bit)](https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition/releases/download/v0.7.74-hd2tools.44/scripts-dist-windows.zip)
- [Linux (64-bit)](https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition/releases/download/v0.7.74-hd2tools.44/scripts-dist-linux.tar.xz)

**CLI Only: Extract the helper scripts archive into the `filediver` folder (the same folder containing the executable, e.g. `filediver.exe`).**

## Export features (upstream Filediver)
- Video to bink/mp4
- Audio to ogg/aac/wav
- Images/textures to png
- 3D models to gltf/blender (with bones, textures and animations [needs flag])
- Prefabs
- Text tables to JSON
- ...and more

The GUI browses every file of the game with a live preview (models, textures, audio, video, text,
animations with upstream's animation player) and exports what you pick.

## What this fork adds
All of it reads game files offline. Nothing here touches the running game, online services or
anti-cheat.

### Browser
- **Folder tree**: the file list as folders, like Windows Explorer: open only what you need, a path bar,
  arrow keys, and one "Unnamed files" folder (split by type) for files whose names nobody knows yet.
  Right-click a folder to export everything in it. "List" switches back to the flat list.
- **Excel-like lists**: the Browser list, folder tree, diff list and cut list share one table: a funnel on
  every column (sort, text contains, tick list of values, at least / at most for sizes), extra columns on
  right-click (archives, hash, sizes, first/last build...), and an **export size** estimate per row and for
  the selection that learns from your own exports. The Types/Archives filters open as drop-downs.

### Game builds and versions
- **Game version archives**: open any archived game build straight from a deduplicated chunk store
  (`--build`, `--list-builds` in the CLI, a build picker in the GUI) and step through the versions of one
  file across builds with a version slider. `cmd/tools/archive-check` checks an archive.
- **All builds** (Tools menu): search every file of every archived build at once and see in which builds it
  is; filters for files that are gone, new, resized or came back. `--find-builds PATTERN` in the CLI.
- **Diff from last build**: lists only the files that differ between the browsed build and the one before
  it (or any build you pick): added, removed and changed, each with its own filter, plus "Copy list".
  Click a row to preview it; removed files preview from the older build.
- **Cut content browser**: lists assets that are gone from the newest build and previews them from the
  first build that had them. Tick cut files and "Export ticked cut files" exports them from their own
  builds into the output folder, with the files they use (materials, textures, bones, animations...),
  and says where they went.
- **Cut content downloads** (Tools menu, companion mode): with BuildArchiver (`BuildArchiver.Cli`,
  [Norftech-HD2-Archive](https://github.com/IveConqueredAllTheChippy/Norftech-HD2-Archive)) and the
  Patch Exporter next to Filediver, no archive needed: pick cut assets from the list that ships with
  Filediver and a build, then **Download** (only the parts of that build which hold them, with your own
  Steam account) or **Download as patch** (written as a `.patch_N` archive). Nothing is put into a game
  install. The window says **about how many MiB** a download takes before it starts (from
  `lean-sizes.tsv.gz`, shipped next to Filediver), and a lean download opens with **"Only what this
  download holds"** ticked, so the Browser lists only the files that were downloaded.
- **Release-build support**: fixes so the 2024 release builds of the game load.

### Model Grid and Preview
- **Used in** (Tools menu, or "Used in" in the Metadata window): every file that uses the picked file,
  as a tree (a marker unit leads to the prefabs that place it and the levels that place those), from units,
  materials, state machines, levels, prefabs, plants and packages; click a name to jump there, Back to
  return. "Search every file" finds the name hash in any file's data. Also `cmd/tools/usedin`.
- **Model Grid**: a grid of rendered tiles for the units of a build. It follows the build diff (only the
  units in the diff list, coloured like the list; removed units render from the older build), and sorts by
  name, folder, triangles, model size or file size, with a second "then by" key.
- **Cut content in the Model Grid**: with the cut-content list open, "Render cut units" gives every cut
  unit a tile, each rendered from the first build that had it, filled in build by build. Preview only,
  kept apart from the build's own tiles. They have the same tabs as the rest.
- **Grid filters**: Animated only, Has decals, Named only, armour pieces only / none, Hide "no preview", and the
  diff's added / removed / changed boxes.
- **Grid tabs**: Units, Levels, Buildings & large, Armour, Capes, Vehicles, Decals, Everything else and
  No view. Armour (with or without its cape), capes and vehicles are drawn whole (kits on a body, vehicles with their guns), with
  bigger tiles; Levels has the `.level` files (whole stamps and prefab sets) and the terrain stamps;
  **Decals** shows every decal sheet of the build (found by hash) with the models that use it; Everything
  else has prefabs and SpeedTree plants; No view lists the units that cannot show anything and why. Only
  the open tab renders. Level tiles load every unit the level places, so they draw when clicked
  ("Draw all level tiles" draws every visible one).
- **Grid follows the selection**: pick a file in the Browser and the grid scrolls to its tile ("Follow
  selected", "Find selected"); a text box filters the tiles; arrow keys move through the grid.
- **No empty or white tiles**: visibility masks are applied (vehicles, Chargers, the oil rig and more),
  many more materials find their colour map, character skin and untextured materials are coloured,
  failed textures become a grey placeholder instead of breaking the next mesh. Tiles that still draw
  nothing show a wireframe and say why. `cmd/filediver-gui/gridharness` renders a whole build offline
  to check this.
- **Armour labels**: armour units show their kit and slot, e.g.
  "SA-25 Steel Trooper [Armor] / left shoulder slim accessory".
- **Kit batch renders**: render every customization kit to PNG (see `FILEDIVER_RENDER_KITS` below), and
  kit thumbnails in the GUI.

### Viewport (Preview and grid tiles)
- **Lighting presets**: Studio (default), Bright, Sunset, Dark or Classic, from the lightbulb button, with a
  gradient background; optional **sky** behind the Preview: a planet's by day, at sunset or by night (worked
  out from the game's settings of its air), space, or one of the engine's sky pictures.
- **Planets, moons, gas giants, rings and suns** in their own colours, planets with their clouds and haze.
- **See-through glass and effects**: glass, visors and windows blend at an adjustable opacity; water,
  smoke and glowing effects blend or glow instead of covering the model.
- **Energy shields** glow see-through in their own colour (Illuminate shields, the champion's hand shield,
  the mothership dome, gates, the directional shield, Sting kits); a toggle hides them.
- **Post-processing** (optional, off by default): ambient occlusion, bloom, tone curve and sharpening for
  the Preview, with Game-like, Cinematic and Clean presets or your own sliders.
- **Sky spheres in levels**: the sky dome and the planets, moons and suns a level places are drawn behind
  the level around the camera, like the game (or as placed, or hidden), instead of big spheres in the middle
  of the map.
- **Capes with their emblems** and colour fades, from each cape's own colour table.
- **Bare skin on armour** (Predator, Jaguar, Hell-Bent, Twigsnapper, Beast of Prey) shows its real colour
  instead of black, from the game's own skin tone table.
- **Texture baking** (from upstream; the oven button above the preview): saves the colour, normal and
  AO/roughness/metal of armour, helmets and capes as PNG.
- **Ambient critters** (swamp bugs, alien dragonflies, jellyfish) draw half see-through with their glow.
- **Fewer white or broken models**: screens, planets and props whose only picture is a generic texture,
  capes with correct UVs and colours, building colours and decals,
  meshes the unit does not list (hellpod rigs), static parts of skeleton units, own-shader flesh (elite
  cyborg), meshes without UVs, black models after the archive filter.

### Every file shows something
- **Readable view for any file**: files without a preview of their own (particles, physics, shaders,
  fonts, Lua...) show a tree of the fields that can be read, the names and text found inside, and a hex
  view. A preview that fails shows the same view under its error; "Inspect bytes" in the Metadata window
  opens it for any file.
- **Physics info**: actors, mass, shapes and vehicle values (engine, gears, brakes, wheels), read only.
- **State machines** as a readable tree: states, clips, transitions, blend variables and events.
- **Lua** exports as `.luac` for outside decompilers plus a readable listing; **plain PCM audio** plays.
- **Sound banks and single sounds** show under each sound which of the game's events play it, how far they can be heard, how
  long they last and whether they loop.
- **Video sound**: videos play with sound in sync (mute, volume, sound picker). Newer builds keep no
  sound in their videos: Filediver takes the sound the game's own video table names (ship ads and
  segments), else the cutscene sound of the video's exact length.
- **Bink 2 pictures**: newer builds' `.bk2` videos show their pictures in Preview and export to `.mp4`
  (decoder: libbink2). The game's newest Bink 2 revision decodes without its filters, so some videos get
  dark blocks between keyframes; export as `.bk2` for the exact video.

### Export fixes
- **Every type exports**: types without a converter export their raw data plus a readable report
  (`.txt` + `.json`). Configs and render configs export as JSON, runtime fonts as `.ttf`/`.otf`, mouse
  cursors as PNG, shader libraries as `.dxbc` shaders, Wwise dependency and metadata tables as JSON / a
  table with Wwise names. The Browser's type filter lists the rest as "Raw + report only".
- stl for 3D printers: one closed model in millimetres, with the fine detail of the textures as real shape
- glTF/glb: armour, vehicle and weapon colours baked into a base colour texture; valid files, large glb
  files with their `.bin`, one failing file no longer ends a batch. A .blend export no longer hangs.

### Kit Assembler (Tools menu)
- Click any part in Preview (or search) and it lists every assembly the part belongs to.
- **Armour kits**: every armour kit with its passive bonus. Builds that seal their armour tables are
  covered by kit data Filediver carries (92 sealed builds, 2024-03-06 .. 2026-12-08, ids and values only);
  kits missing from a table are put together from their packages.
- **Mounted parts**: units that carry other units on named nodes (FRV guns, combat walker arms, turrets,
  Automaton and Illuminate weapons...). "Assemble in Preview" places each part on its parent's node with
  its own damage masks, paint (vehicle skin picker) and material swaps; mounts with several fitting parts
  get a picker, and parts that scripts attach can be added with an offset. Mounts and masks come from the
  opened build's own data.
- **Capes**: assembled armour wears its cape (show or hide it), coloured by the set's own cape kit or any
  cape kit you pick; the cape kit's textures go with the set's export selection.
- **Skin tone** picker for armour that shows bare skin.
- **Mix and match**: put an armour, a helmet and a cape from different sets together, then assemble or
  export the mix.

### Animations (Tools menu)
- One Animations window for any unit in Preview: its state machine clips with the state that plays each,
  blend states (clips mixed by weight sliders), clips its state machine does not link, and the diver clips
  named after it with their seats.
- **Divers seated in Preview**: a diver clip seats a diver on its seat and plays together with the unit's
  matching clip (the door opens while the diver climbs in).
- Export a unit with the ticked clips plus diver dummies on its seats to glTF.
- With an animation file open, it lists the units that play it and plays it on one of them.
- Clips of the 8.0.0 builds play correctly (hashed float tracks, the 91-bone diver skeleton, skinning with
  the skin's own bind pose: no more stretched "noodle" limbs), and Kit Assembler parts follow the clip.
- Bridge crew clips fit male and female crew, units without skin data (the admiral) follow their bones, and
  the Bile Titan's area attacks no longer tear its body.
- Clips of the release-day builds play on the right bones too (the resupply and support weapon pods);
  `cmd/tools/legacyanim` checks a build's units for the two causes.

### Sample Mission (Tools menu)
- Makes a mission map from the game's own recipe for any planet: countryside, Super Earth city, Automaton megafactory
  or Super Earth colony, with or without a fight, and exports it. It is a map like the game's, not one you played on.

### Open a mod (Tools menu)
- Shows a mod (.zip, .7z, .rar, folder or patch file) over the game's files with the options you tick, in the Browser,
  the Preview and exports. The mod and the game are only read. Ask the author before you share what you export.

### Planets (Tools menu)
- Galaxy: the war table's map with sectors, supply lines, planets and black holes, on any day since March 2024.
  Drag to move, wheel to zoom, right drag to tilt, hover for details, double click to open a planet. Play the
  time line or jump to a moment. The history is bundled, from the community's
  [helldivers-history](https://github.com/sebsebmc/helldivers-history) archive; no server is asked.
- Every planet in the game's files as the ship's hologram table draws it, on or off the current war map.
  On the holotable it is as large as on the ship; "Haze" makes the hologram milkier or shows the bare planet.
- The galaxy map also has the gloom, your destroyer, the Democracy Space Station and the flags of special
  forces, as they stood on 2026-12-29.
- Cities and megafactories stand on the globe as small glass blocks with their icon, name and health.
- Drag to turn, wheel to zoom, right drag to walk around the holotable, click a city to pick it.
- Flat map: 14 projections of the same surface, among them the Euler spiral, orange wedges, Mercator and
  the circle around a place of your choice. Drag turns the globe under the map, right drag moves the map.
- City spots of most planets are worked out from the game's placement steps; they were right on the two planets compared in game.
- Save: large pictures of any view, whole flat maps, a ground picture to wrap around a ball, or the planet as a
  ready ball for Blender (.glb).
- Planet models also show their real colours in the normal preview.

### Game Stats (Tools menu)
- The game's settings tables as a catalogue: stratagems, weapons, throwables, backpacks and other gear,
  enemies (health, body zones, attacks), armour and passives, and the Helldiver. Key stats first, then every
  field of the components, projectiles, explosions and damage rows.
- **Patch history**: stats of 104 past builds (2024-02-08 .. 2026-12-10), including the ship videos, ship as plain text, so no key and
  no build archive are needed for them. A build slider, a compare build and "changes only" show what a
  patch changed, with green or red arrows for better or worse for the player. Click a stat to see its value
  in every build.
- **New patches without a new Filediver**: with a key file of your own, open the new build and press
  "Add to my stats history"; its stats (values only) are kept in Filediver's data folder and join the
  history from then on.
- **Print patch notes**: every stat that changed between two builds, written like the wiki's patch notes,
  as Markdown or as a web page anyone can open in a browser. One list, or one section per patch.

### Asset names
- About 10,500 asset names found by name guessing added to `hashes/`, and `cmd/tools/addnames` to add more
  (see [FORK.md](FORK.md#adding-newly-found-names)).
- **Name Guesser** (Tools menu, needs the optional add-on above): guesses the names of unnamed files on an
  NVIDIA GPU (CPU fallback): known names with words swapped, misspellings, word combinations per folder.
  Guess every unnamed file, only the files new in a build, or hand-picked **target groups** with hint words.
  It runs in its own window, keeps going when Filediver closes, can be stopped and continued, and also runs
  on its own (`filediver-nameguess -game <folder>`). Found names load into Filediver.

### Small tools (cmd/tools)
- `hd2icons` exports icons; `kitdata-export` and `entitydata-export` make the plain kit and entity data
  for new builds; `entitydata-history` shows how entities changed across builds; `gamestats` makes the stats
  history; `archive-check` and `addnames` as above; `inspect` prints the readable view of any files; `animcheck`
checks every animation clip of one or more builds and `animnames` guesses the names of unnamed clips;
`videoaudio` finds the sound of a video; `decals` lists a build's decal sheets and the models using them. Upstream's tools are listed in
  [cmd/tools/README.md](cmd/tools/README.md).

### Builds with sealed tables
Builds from 2024-03 on seal their settings tables. Filediver ships **no key**: it carries plain data
extracted from known builds (kits, mounted parts, stats). For a newer build, point
`FILEDIVER_HD2_KEYFILE` at a key file of your own; it is read at run time and never stored.

## Environment variables (fork)
| variable | meaning |
|---|---|
| FILEDIVER_GAMEDIR | game folder override |
| FILEDIVER_HD2_KEYFILE | path of a key file of your own, for builds newer than the data Filediver carries; read at run time, never stored |
| FILEDIVER_RENDER_KITS | output folder; starts the GUI in batch mode and renders every kit to `<kit id>.png` plus `manifest.json` |
| FILEDIVER_RENDER_ONLY / _SIZE / _DEBUG | kit ids to render, width in px, per-kit log |

## Usage
**See the [Wiki](https://github.com/xypwn/filediver/wiki)** (upstream)
  - [CLI Basics](https://github.com/xypwn/filediver/wiki/10-CLI-Basics)

## Links
- [HD 2 Archive Labelling](https://docs.google.com/spreadsheets/d/1oQys_OI5DWou4GeRE3mW56j7BIi4M7KftBIPAl1ULFw) (IDs can be used with -t option)
- [Helldivers Archive Discord server](https://discord.gg/y7P38h2B9Q)
- Upstream Filediver: [xypwn/filediver](https://github.com/xypwn/filediver). Please report problems with the
  fork's tools on this fork, not upstream.

## Credits
- Filediver itself: [xypwn/filediver](https://github.com/xypwn/filediver) and its contributors. All credit for
  the extractor, its formats and its preview goes to them.
- Fork additions: IveConqueredAllTheChippy. Some ideas (grid sorting, blend states, unlinked clips, playing a
  browsed clip on its unit) come from mrbluehi's fork, evil-ai-filediver; the code here is our own.
- The war history behind the galaxy map: the community's public archive
  [helldivers-history](https://github.com/sebsebmc/helldivers-history); names of the war's
  effects: [helldivers-2/json](https://github.com/helldivers-2/json) (MIT). What some unnamed stats do was looked up in
  HellForge's field notes and checked against the game's tables; no HellForge code is used.
- Filediver icon by @gobashroom on [HD2 Modding Discord](https://discord.gg/helldiversmodding)
- Filediver builds on a lot of work from other people. This includes:
	- [Hellextractor by Xaymar](https://github.com/Xaymar/Hellextractor)
		- Basic binary file structure
		- Unhashed resource names/types (.txt files)
	- [vgmstream](https://github.com/vgmstream/vgmstream), [ww2ogg by hcs](https://github.com/hcs64/ww2ogg) and [bnkextr by eXpl0it3r](https://github.com/eXpl0it3r/bnkextr)
		- Wwise audio formats
	- [ImageMagick](https://imagemagick.org)
		- DDS texture decoding
	- [Accurate HD2 Shader by Thejudsub](https://discord.com/channels/1210541115829260328/1222290154409033889) on [the Helldivers Archive Discord server](https://discord.gg/y7P38h2B9Q)
		- The most accurate Blender material replicating the game's procedural shaders

## Hacking
### Running
- `go run ./cmd/filediver-cli` / `go run ./cmd/filediver-gui` / `go run ./cmd/filediver-nameguess`
### Setup blender importer for development
- `uv venv --python 3.11`
- `uv pip install -r scripts/requirements.txt`
- `set FILEDIVER_BLENDER_IMPORTER_COMMAND=uv run scripts/hd2_accurate_blender_importer.py` (CMD) or `$env:FILEDIVER_BLENDER_IMPORTER_COMMAND="uv run scripts/hd2_accurate_blender_importer.py"` (PowerShell)

## Support Norftech
If you like my work, consider supporting me on [Ko-fi](https://ko-fi.com/fatchippyman).
Every donation goes straight to Norftech R&D (mostly chippy teas). Up the Norf.

## License
- Upstream Filediver: Copyright (c) filediver contributors, 3-Clause BSD License ([LICENSE](LICENSE)).
- This fork's additions: Copyright (C) 2026 IveConqueredAllTheChippy, GNU General Public License v3.0 or
  later ([LICENSES/GPL-3.0-or-later.txt](LICENSES/GPL-3.0-or-later.txt)). The fork as a whole is distributed
  under GPL-3.0-or-later, with upstream's BSD notice kept. See [FORK.md](FORK.md#licence).
- Bink 2 decoder: [libbink2](https://github.com/raynorpat/libbink2), GNU Lesser General Public License 2.1 or
  later ([LICENSES/LGPL-2.1-or-later.txt](LICENSES/LGPL-2.1-or-later.txt)), sources in `bink/bink2dec/`.
- Map projections: [flatsphere](https://github.com/gracefulearth/flatsphere), MIT License
  ([LICENSES/MIT-flatsphere.txt](LICENSES/MIT-flatsphere.txt)).
