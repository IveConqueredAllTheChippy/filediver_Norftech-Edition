# About this fork

This is a fork of [xypwn/filediver](https://github.com/xypwn/filediver), based on upstream v0.7.64
(commit `21ae4cb`) with current upstream master merged in. All credit for Filediver itself goes to its
authors and the people listed in [README.md](README.md).

## Licence
- Upstream Filediver code stays under its BSD-3-Clause licence: [LICENSE](LICENSE), notice unchanged.
- Everything this fork adds (new files, which carry an `SPDX-License-Identifier: GPL-3.0-or-later`
  header, the fork's changes to upstream files, and the names it adds to `hashes/`) is
  Copyright (C) 2026 IveConqueredAllTheChippy and licensed under the
  **GNU General Public License v3.0 or later**: [LICENSES/GPL-3.0-or-later.txt](LICENSES/GPL-3.0-or-later.txt).
- So the fork as a whole (source and builds) is distributed under GPL-3.0-or-later, with the BSD notice
  kept for upstream's code, as the BSD licence allows.

## What the fork adds (one commit each, in order)
1. **release-build-compat**: small fixes so release builds of the game load.
2. **hd2launch**: launch helpers, model grid and unit preview changes.
3. **vehanims**: vehicle animation viewer; exports a vehicle with a diver dummy per seat to glTF
   (now part of the Animations window, item 22).
4. **armorset**: armor set browser with passive bonuses.
5. **kitbatch**: batch renderer for customization kits (see below) and kit thumbnails.
6. **icons**: `cmd/tools/hd2icons`, a small CLI that exports icons.

Then upstream master was merged in, and on top of that:

7. **game version archives**: open any archived game build straight from a deduplicated chunk store
   (`--build`, `--list-builds`, build picker in the GUI), a version slider that steps through the
   versions of one file across builds, and `cmd/tools/archive-check`.
8. **cut content browser**: lists assets that are gone from the newest build and previews them from
   the first build that had them (testing only, preview only, no export). The list (17,760 files,
   builds up to 2026-11-11) is built in; a newer `cut-content.tsv` in the archive folder or next to
   the exe is used instead. Unnamed rows get names from `hashes/` at load.
9. **armour piece labels**: armour units show their kit and slot, e.g.
   "SA-25 Steel Trooper [Armor] / left shoulder slim accessory".
10. **found names**: about 9,650 asset names recovered by name guessing (7,161 file paths and other
    64-bit names, 2,493 thin names) added to `hashes/`, and `cmd/tools/addnames` to add more.
    After merging upstream master (December 2026), 4,923 of the 64-bit names and all thin names are
    still in addition to upstream's lists.
11. **upstream merge**: current upstream master merged in; its metadata cache is used for plain game
    folders, not for archived builds.
12. **diff from last build**: a button ("Diff from last build") next to "Cut content" lists only the files that differ
    between the browsed build and the build before it (or any other build picked in the list):
    added in green, removed in red, changed in yellow, each kind with its own checkbox, plus the same
    filters as the cut browser and "Copy list" (tab separated). Changed means other contents
    according to the version history once "Find versions in all builds" has run; before that, a
    changed part size. Clicking a row previews it (removed files from the older build).
13. **GPU found names**: 292 more asset names (308 exact 64-bit hits of the GPU name guesser, 16 of
    them already known) added to `hashes/`.
14. **model grid follows the build diff**: while the diff list is open, the Model Grid shows only the
    units among the diff rows shown (so "added" alone shows only new units), labels coloured like the
    list; removed units are rendered from the older build. Clicking a tile selects and previews its
    row. While the cut-content list is open, the grid shows cut units on request (item 34).
15. **no more empty Model Grid tiles**: tiles of units with visibility masks (vehicles, Chargers,
    the oil rig and many more) were empty because the grid never applied the default masks; a stale
    OpenGL error could also make a mesh skip its material, and gib-only units started hidden. Tiles
    whose materials still draw nothing are shown as a wireframe, and a tile that cannot be drawn says
    why in its tooltip. `cmd/filediver-gui/gridharness` (build tag `gridharness`) renders every unit of
    a build offline and lists drawn / empty / no preview, to check this.
16. **Model Grid sorting**: "Sort by" Name, Folder, Triangles (what the tile shows), Triangles (all
    LODs), Model size or File size, ascending or descending, with a second "then by" key and an
    optional figure in each label; every tile's tooltip lists its figures. Triangles and size come
    from the same mesh choice the preview uses (one shared function now). The idea of sorting the grid
    this way comes from mrbluehi's fork, evil-ai-filediver; the code here is our own, written without
    copying any of it.
17. **more GPU found names**: 347 more asset names (346 from the focused run on the 2026-12-08 build,
    1 from GPU run 1), all exact 64-bit file hash matches.
18. **armour kits of sealed builds without a key**: builds from 2024-03 on seal their armour and
    passive tables. Filediver carries the kit data of 91 known sealed builds (2024-03-06 .. 2026-12-08)
    as plain JSON in `app/kitdata/` (ids and values only: no table bytes, no key), recognised by the
    SHA-256 of the sealed table. `cmd/tools/kitdata-export` makes those files from builds you have,
    using your own key file. Kits missing from the table in use are put together from their
    `armor_kits` packages ("(new: from package)").
19. **unpainted (white) models**: many props, boxes, weapons and trim-sheet meshes drew white in the
    Model Grid and the preview. Their material uses a shader Filediver does not model, and the plain
    fallback only knew a few names for the colour map; it now also takes `base_color_metal_map`,
    `base_color`, `color_map`, `diffuse_map` and similar names (and more normal-map names), and no
    longer reads the metalness/roughness in a colour map's alpha as cut-out. A texture that fails to
    load or convert now becomes a grey placeholder instead of an invalid texture (that left an OpenGL
    error behind and the next mesh skipped its material), 16-bit textures convert, and LUT ("paint")
    materials wait for the shared detail texture array: the Model Grid used to start before it was
    decoded and kept a broken copy for the whole session. Untextured materials (placeholders, standard
    materials with the colour map switched off) now draw in their base_color setting, character skin
    (character_lut: grayscale map + colour gradient) is coloured, the fallback's per-material switches
    are set when the material is used (the shader is shared, so the last loaded material used to
    decide for all), and a unit whose only mesh looks like a helper (the SEAF medic backpack, "medi_c")
    shows it instead of nothing. Not related to the sealed tables.
20. **game stats**: a Game Stats window (Tools menu) shows the game's settings tables as a catalogue:
    stratagems, primaries, secondaries, support weapons, throwables, backpacks and other gear, each with
    key stats (damage, armour penetration, fire rate, magazines, cooldowns, codes...) and every field of
    its components, projectiles, explosions and damage rows, named with the names of the 2024 typelibs
    (`dltables/data/names.txt.gz`; carried-over names are marked "?"). Stats of 103 past builds
    (2024-02-08 .. 2026-12-08) ship as plain text in `gamestats/data/stats-history.tsv.gz`, so no key
    and no build archive are needed for them; a newer opened build is read with the user's key file.
    A build slider (or "Follow version slider"), a compare build and "Changed only" show what a patch
    changed; clicking a stat lists its value in every build. Packages `dltables` (typelib and table
    decoder) and `gamestats` (catalogue, history, diff); `cmd/tools/gamestats` makes the history.
    Also enemies (Terminids, Automatons, Illuminate: health, body zones, attacks), armour with its
    passives, and the Helldiver. A changed number gets a green or red arrow by whether it is better
    or worse for the player (reversed for enemies). About 20 field names the typelibs lack come from
    what community stat tools read at those offsets (`dltables/data/extra-names.tsv`, names only).
21. **Kit Assembler** (was the Armor Set window): click any part in Preview (or search) and it
    lists every assembly the part belongs to. "Armour kits" is the old armour set view;
    "Mounted parts" covers the 124 live entities whose unit carries other units on named nodes
    (MountComponent: FRV guns, combat walker arms, the GATER turret, Automaton and Illuminate
    weapons, ...). "Assemble in Preview" places each part on its parent's attach node, with
    each part's own damage masks, paint (vehicle skin picker) and material swaps; a mount with
    other parts that fit it gets a picker (combat walker arms), and parts that scripts attach
    (oilrig_tank) can be added with an offset. Mounts, units and damage masks come from the
    opened build: read from its own tables when plain (release builds) or a key opens them,
    else from the plain entity data filediver carries for sealed builds 2024-03 .. 2026-12-08
    (app/entitydata, ~1 MB, made with cmd/tools/entitydata-export; never the tables or the
    key). cmd/tools/entitydata-history shows how entities changed across builds.
22. **one Animations window** (replaces the Vehicle Animations window of item 3) for any unit open in
    Preview: its state machine clips with the state that plays each, its blend states (clips mixed
    by weight sliders, played in step), clips in its animations folder that the state machine does
    not link, and the diver clips named after it with their seats. Click a clip to play it on the
    model with upstream's animation player (play/pause, time, speed, loop, root motion). One export
    writes the unit with the ticked clips plus diver dummies on seats. With an animation file open,
    it lists the units that play it ("Find every unit that plays it" scans the build's state
    machines) and plays it on one of them. Also fixes upstream's player for vehicles: nodes outside
    the .bones list kept identity instead of their bind pose, so FRV bodies rendered sheared.
    Playing blend states, unlinked folder clips, and playing a browsed clip on its unit are ideas
    from mrbluehi's fork, evil-ai-filediver; the code here is our own, written without copying any of it.
23. **divers seated in Preview**: a diver clip's play button seats a diver on its seat of the unit
    and plays it together with the unit's matching clip (frv_enter_front_left with enter_driver:
    the door opens while the diver climbs in); each diver has its own skeleton and follows its
    seat node; the timeline scrubs both.
24. **name guesser add-on** (Tools > Name Guesser): a separate download (`filediver-nameguess`, under
    Settings > Extensions, or put next to Filediver) that guesses the names of unnamed files on an NVIDIA
    GPU (about 25 billion names a second on an RTX 4080; CPU fallback) with the multi-step strategies of
    the name guesser: known names with words swapped, misspellings, free word combinations per folder.
    Filediver writes a job folder and starts the add-on in its own window; it keeps running when
    Filediver is closed (optionally Filediver closes itself), can be stopped and continued, and also runs
    on its own (`filediver-nameguess -game <folder>`, or with no arguments to continue the last job).
    Choose every unnamed file, only the unnamed files new in the build (from "Diff from last build"), or
    only **target groups**: hand-picked files with hint words, e.g. a group "crew heads" with the words
    `human head crew`, so the guesser builds names around those words in likely folders first. Found names
    are loaded by Filediver at start (and by "Load found names into Filediver"). A table key file of your
    own, if you have one, lets the add-on read the sealed settings tables for extra words; only its path
    is stored. Source: `cmd/filediver-nameguess`, shared job format in package `nameguess`.
25. **building colours and decals** (playground set and the rest of the building family): the
    preview reads one whole texel of the colour table (`texture_lut`) instead of a filtered read on the
    border between two rows, so the playground units are blue and yellow instead of a blue+yellow green;
    decals are drawn only where the decal UV set lies inside the 0..1 square, so the decal sheet no
    longer repeats over the whole model (the carousel keeps its emblem, the playhouse shows none).
26. **aircraft tiles**: some units carry a mesh bounding box hundreds of metres wide in their header
    (8.0.0: cyborg_fighter, cyborg_gunship, illuminate_attack_ship), so the Model Grid framed them
    as a dot or an empty tile. When the header box is more than 4 times the mesh's own size, the
    preview uses the box of the mesh's vertices instead.
27. **real model size in the Model Grid**: "Model size" now measures the vertices of the shown meshes
    (read straight from the GPU data), so units whose file states a much larger size (armour arm and
    shoulder pieces stating 1.75 m for 0.2 m, hellpod props, the hive lord's parts, the aircraft of
    item 26) no longer sort among the large ones. A `*` after the size in a tile's label marks such a
    unit and its tooltip gives both sizes; the new sort "Size mismatch" lists them, largest factor
    first (48 units in the 2026-12-08 build). gridharness `-measure [-part i/n]` lists them offline.
28. **GPU found names, round 3**: 212 more names: 184 asset names from the focused run on the
    2026-12-08 build (exact 64-bit file hash matches) and 28 animation state and entity names found
    inside game files by GPU run 1 (64-bit hash matches, checked by eye).
29. **viewport lighting and background**: Preview and Model Grid tiles get a gradient
   background and a fixed studio light rig (key, fill and rim light set relative to the camera, plus a
   sky/ground ambient that also shows in reflections) instead of flat grey and a light at the camera. The
   lightbulb button in the Preview toolbar (also Preferences > Viewport lighting) picks Studio (default),
   Bright, Sunset, Dark or Classic (upstream's look); the choice is saved. All of it is shader
   constants plus one fullscreen triangle, so frame time does not change. Empty-tile detection now
   reads the depth buffer instead of comparing against the grey. `gridharness -look <preset> -size <px>`
   renders with a preset (default Classic, which its EMPTY count needs).
30. **accurate capes**: The mesh loader skipped the two [4]float16 items that follow a
   [4]float16 normal without reading them, so every later item of such a vertex (UVs, bone weights) was
   read 8 bytes early; capes got scrambled UVs. They are the tangent (type 2) and bitangent (type 3);
   they are now read into the mesh, which also gives capes a working tangent frame (before, only the
   ambient light reached them, which looked brown) and fixes glTF export of these meshes. The cape
   material draws with its own rule: the kit's id mask picks LUT row 0-3 by its R/G/B channels, alpha
   cuts the outline, the inside uses row 4, and column 0 of the row is the colour (the armour
   detail/decal path is skipped). `gridharness -kits <ids|type> -kitmax N` renders kit pictures offline.
31. **static parts of skeleton units**: A vertex whose bones have no matrix (all zero) was
   skinned to the origin, so static meshes of units with a skeleton drew nothing and their tile fell
   back to a wireframe (the playground monkey bars, which now show their blue and yellow paint). Such
   vertices now keep their rest position; one compare per vertex.
32. **see-through glass** (optional): "See-through glass" in the lightbulb popup (and
   Preferences) draws glass slots, slots on glass base shaders and the hidden "transparent" slots
   (windows, visors) after everything else, blended at 35% and sorted back to front by mesh. Off by
   default, and with it off nothing changes. The material shaders are untouched (constant-alpha
   blend), so the cost is one small sort. Not order-independent: meshes that cross each other can
   blend in the wrong order. `gridharness -glass` renders with it on.
33. **white materials**: Untextured materials that keep their colour in
   concrete_basecolor (big wall kit, tutorial walls) or in basecolor/albedo_color/diffuse_color
   now take it instead of plain white; hologram effect shaders draw hologram blue instead of
   white. The biosphere dome has no glass material: its single material draws its own colour map.
   `HARNESS_MATS` also lists material settings.
34. **cut content in the Model Grid**: while the cut-content list is open, the button "Render cut
    units" gives every cut unit the list shows a tile, each rendered from the first build that had it
    (the same build the list's preview uses). It opens one build at a time, oldest first, and only
    the builds the list's current filter needs; the next build opens in the background while one
    renders, and the tiles fill in build by build (Pause stops it, rendered tiles stay). Cut tiles
    have their own renderer and cache, labels in violet, and never mix with the build's own tiles.
    Clicking a tile previews it like a click in the list. Preview only, no export.
35. **Model Grid filter checkboxes**: "Animated only" (units whose state machine plays at least one
    clip, found by a background scan once per build; for cut units, while their build is open),
    "Named only", armour pieces only / none, and "Hide no preview". While the grid follows the
    build diff it also has the added / removed / changed boxes of the diff list. A line under the
    controls says how many tiles the filters keep.
36. **Kit Assembler parts from any archived build**: with a game version archive open, "Parts from
    build" picks another build; the "Mounted parts and units" tab then lists that build's assemblies
    (its own mounts and units: from its tables when plain or a key file opens them, else the built-in
    entity data) and its single units by name, and assembles them in Preview straight from that
    build's archived files: the cut APC, the release FRV or the LAV without switching the browser to
    their build or unpacking it. Only the build's archive list is opened. Preview only, no export.
37. **animated assemblies**: the Animations window works on a Kit Assembler scene. A part picker
    lists the assembly's units; each plays its own clips (the base on the preview's player, every
    other part with a skeleton on one of its own), and mounted parts follow their attach node while
    the part they hang on moves (a gun on a turning turret, walker arms on the body).
38. **blend weights from the state's formula**: a blend state's own weight expressions (over the
    state machine's animation variables) are evaluated: sliders for the variables the formula reads
    set the clip weights the way the game does. The functions follow Autodesk Stingray's
    documentation of custom blend states (match, match_range, match_2d, match_range_2d); manual
    weights remain one tick away.
39. **kit and entity data of builds with an odd table layout**: when filediver's fixed table structs
    do not fit a build (2024-05-14), kit data and entity data are read through that build's own
    typelib instead (same results as before on every layout the structs fit). `kitdata-export` and
    `entitydata-export` take `-store <archive> <build>` to read a build straight from the archive.
40. **name guesser: package-based guessing, thin-hash and Wwise modes, Found names list**:
    - Every file name run now starts with **package-based guessing**: an unnamed file is named after
      the named files of its own package. From the known names the add-on learns, per file type,
      which folder (relative to a neighbour), prefix and ending files get (a material in
      `materials/m_<unit>`, textures `textures/<unit>_nar`, ...), and tries them on every package with
      unnamed files, plus names made of the package's own words. Quick even on the CPU.
    - **Thin hashes** mode: the 32-bit names files use inside them (bones, animation events and
      variables, entity settings, level variables), guessed file by file from the named ones next to
      them. **Wwise sound events** mode: event names guessed sound bank by sound bank from the named
      events (FNV-1); Full adds a wide GPU search that keeps only names whose thin hash a file of the
      build also uses. 32-bit hits get a tier: A (two hashes agree), B (unlikely to be chance),
      C (check by eye); A and B are loaded into Filediver like found file names.
    - **Found names** (in the Name Guesser window): every hit of every job in one list. Sure hits start
      ticked, tier C and "other" hits unticked. The ticked names are saved as a hash+name file for
      `cmd/tools/addnames`, which can be run from there (dry run first) on a Filediver source folder.
    - `filediver-nameguess -mode thin|wwise`, and `-holdout 0.05` to measure a strategy: it hides
      that share of the known names and reports how many come back.
41. **game stats: names kept across patches, real better/worse arrows**: when a patch moves a
    settings table's fields, the stats whose names were lost come back: the column of values a
    stat had before the patch (one value per item) is matched with the column of an unnamed field
    after it, so the stat keeps its name and its history runs on without a break; parents proved by
    one stat (recoil info, spread info) carry over to the stats under them. 65,000 stats were
    rejoined in the bundled history and 12,600 got their name back (marked "?"), and a patch's
    diff no longer lists hundreds of fields as removed and added. The table decoder now names
    reordered fields (packed bools) by their name length, names unnamed fields after their type
    where the type's name has the stripped name's length (a `ProjectileType` field becomes
    `projectile_type`), and gives every flag of a bitfield its own key (before, all flags of one
    word shared one key and only the first survived). The arrows come from a per-field table
    (`gamestats/data/polarity.tsv`) that says, with the game's own description of each field, which
    way is better for the owner; armour passives are read from their in-game description. Stats
    not in the table get a grey arrow (changed, no verdict) instead of a guess.
42. **plain PCM audio**: the few Wwise streams stored as plain PCM (6 in 8.0.0) play in Preview and
    convert to WAV/MP3/OGG/AAC like the Vorbis ones, instead of failing with "unsupported audio codec".
43. **every file shows something readable**: types without a preview of their own (particles, physics,
    shader libraries, fonts, Wwise links, ragdoll and IK profiles, Lua...) open in a readable view with
    four tabs: *Readable* (a tree of fields with their offsets), *Names* (64-bit and thin hashes inside
    the file that resolve to known names), *Text* (embedded strings) and *Hex*. Clicking an offset jumps
    to it in the hex view; "Copy report" copies it all as text. A preview that fails shows the same view
    under its error, and "Inspect bytes" in the Metadata window opens it for any file. Known formats
    found inside a file are listed: Havok tagfiles (SDK version, sections, Havok class and field names),
    DirectX shader bytecode (stage, shader model, chunks), Lua bytecode, RIFF/Wwise, Bink, DDS, PNG.
    Package `stingray/inspect`; `cmd/tools/inspect` prints the same report offline and checks the readers
    on a whole build (`-summary`).
44. **physics info (read only)**: physics files read as header and name ending, blocks, actors (name,
    template, node, flags, mass, shapes with material, filter and position) and vehicle values (chassis
    mass and centre of mass, engine top rpm and peak torque, gear ratios, brake torques, wheel records),
    from the hub's layout notes. Every value is checked for sense and the view says where the layout does
    not fit; nothing is guessed silently. Export writes the raw data plus a `.physics.txt` report.
    Editing physics is left to the hub's vehicle tools.
45. **state machine tree**: the state machine preview gains a "Readable tree" mode (the default): per
    layer every state with its type, loop/additive, clips (with pick chances or blend positions),
    transitions ("on <event>: go to <state>, blend 0.2s, after the clip ends"), end events, driving
    variables, custom blend expressions, masks; plus all variables with defaults and all events.
46. **Lua export**: lua files (Lua 5.1 bytecode) export as `.luac` (the bare chunk, ready for unluac or
    luadec) plus a `.lua.txt` listing of every function: constants, locals, upvalues and a disassembly
    with constants filled in. The preview shows the same listing.
47. **see-through glass and effects**: the item 32 pass gains kinds, picked by slot, material and
    base shader name: glass (glass, optics, visor, "transparent" slots) blends at an opacity set by a
    "Glass opacity" slider (5-95%, default 35%); translucent effects (water, liquids, smoke,
    translucent/transparent effect shaders) blend at 55%; glowing effects (additive, hologram,
    fresnel shaders) are added on top at 45%, so they brighten what is behind them and white effect
    shaders no longer cover the model. "Effects too" (on by default) leaves effects solid when off.
    Sorting uses every instance's own position (assembly parts, repeated nodes), additive groups go
    last. Both settings are saved; `gridharness -glass -glassfx=false -glassopacity 0.5`.
48. **Browser folder tree**: the Browser shows its results as folders, like Windows Explorer or regedit
    ("Folders", the default; "List" is the original flat list, kept in preferences). Folders come from the
    known asset paths and are built again when the search, filters, names or build change (300k files in
    about 0.2 s); only open folders are listed. Files with no known name go into one catch-all folder,
    "Unnamed files (no name known yet)", split by file type with a plain-words hint ("unit (3D models)").
    Path bar over the tree (click a part to go there), Left/Right/Enter close and open folders, a search
    with at most 500 results opens every folder until the search is cleared, right-click a folder to
    open/close all inside, select all inside for export, show only that folder, or copy its path. A file
    picked elsewhere (Model Grid, history, links) opens its folders and scrolls to it. One selection hook,
    `selectBrowserFile`, now serves both views and counts changes in `browserSel` for other windows.
49. **Model Grid follows the selection, tile text filter, keyboard moves**: "Follow selected" (on by
    default) scrolls the grid to the tile of the file selected anywhere (Browser list, diff list, cut list)
    and flashes it; it watches the file open in Preview, not a list widget. A .bones / .physics / ... file
    follows the unit of the same name. "Find selected" does it once; when the grid's own filters hide the
    unit, "Clear grid filters" shows it. The selected tile has an outline. A text box filters tiles by path,
    hash or armour label (all words, -word hides). With the grid focused, arrow keys, Page Up/Down and
    Home/End move the selection (and the Browser follows, as on a click).
50. **Kit Assembler gaps**: storm tank skins (the game's Maelstrom skin collection was tied to the Bastion's
    entity, so the Bastion got both skin lists and tank_storm none; this also fixes the storm tank's skin
    exports). Related parts the data gives no attach node (the game attaches them from scripts) are placed
    on the base's attach_* node named like them (oilrig_tank -> the oil rig's tank node); parts whose node
    is missing are hidden instead of sitting at the base's origin, unless "Show unplaced parts at origin" is
    ticked. Units read from another build (versions slider, cut content, diff grid, "Parts from build") use
    that build's visibility masks, so cut vehicles with UV-tile damage states (colony rover, LAV/APC) no
    longer show every panel at once.
51. **glTF/glb export fixes and armour colour** (upstream code, BSD, offered upstream): a .blend export no
    longer hangs when Blender stops early, and no longer reports success when Blender crashed or wrote no
    file; single-file exports report their save errors; a glb past 4 GiB comes with its `.bin` files; one
    crashing file fails alone instead of ending the batch; texture slots are read in a fixed order with
    their settings reset per slot, and a texture is only reused with the same processing, so a material
    exports the same way every time; single-file material exports work again; valid glTF (alphaCutoff only
    on MASK, clearcoat declared, no empty animation channels); a missing geometry_group is reported.
    Customization (LUT) materials (armour, vehicles, weapons) get a baked base colour texture in plain
    glb/gltf: per pixel the LUT row the id masks pick, its base colour (or camo average), max 1024 px. Not
    for .blend, which builds the full shader itself.
52. **no more black models after the archive filter** (upstream bug): texture references are counted
    per texture, so a material reloaded before it was drawn (the archive filter's LUT reapply) can no
    longer give back references it never took. Before, the shared IBL lookup and detail array could
    drop to zero, get swept a minute later and come back empty: every model black until restart. Both
    are now pinned in the cache, and a texture the cache re-creates is decoded again instead of being
    uploaded empty. `go run -tags gridharness ./cmd/filediver-gui/gridharness/refcount` checks it (needs a
    display; exits 1 on a wrong count).
53. **Excel-like lists with export sizes**: the Browser list and folder tree, the build diff list and
    the cut content list share one table: every column header has a funnel (sort A-Z/Z-A, text
    contains, tick list of values with right-click "only this value", at least/at most for sizes),
    double-click a column border to fit it, right-click a header to show more columns (archives, hash,
    armour piece, named, main/stream/GPU sizes, old size, found by, first/last build...). Each list has
    an "Export size" column and a line "Items selected: N | Export size: ~X | Game data: Y". The
    estimate learns from your own exports (export-sizes.json next to preferences.json, per type and
    format); before that it shows the game data size with a ~. Clicking a grid tile scrolls the diff or
    cut list to that row (the Browser already followed).
54. **export cut content**: the cut list has tick boxes, "Tick shown"/"Untick shown" and "Export ticked
    cut files", which opens each file's first archived build in turn and exports into the normal output
    folder, with a progress bar and Cancel. When it ends, a line says how many files were exported, the
    output folder and the subfolders written (files keep their game path, e.g. content\fac_...), with
    an "Open output folder" button and the error count.
55. **inline Types/Archives filters**: the filter buttons open a drop-down under the button instead of a
    separate window.
56. **mask lists that do not fit the mesh**: a unit's visibility-mask list hides parts by UV tile. When
    most tiles the list shows by default have no triangles on this mesh, the list was written for another
    mesh, and the preview and grid show every tile except gibs and damaged variants instead. Fixes the
    Illuminate staff guy's decoy (`cha_illuminate_guy_staff_fake`), which drew with no arms or legs
    because it gets the real staff guy's list. `gridharness -masks`, `HARNESS_UDIMS=1` for checks.
57. **"no view" reasons**: blue grid tiles in every grid (live, diff, cut content) say why there is no
    picture: not shipped (editor-only dev geometry group, most level markers), geometry group missing, no
    geometry, helper meshes only, no vertex data, no data, unreadable, can't decode, draw failed. One set
    of reasons (`previews.ProbeUnit`, `previews.NoViewReasons`): the grid tabs' background probe sorts units
    by it before anything renders, and a tile that already failed is sorted with the same probe
    (`UnitThumbnails.NoView`); the tooltip has the full reason and the render error.
58. **meshes with unknown names**: when every named mesh of a unit is a helper (collision, shadow) or
    nothing is named, the unit's meshes come from its LOD groups (the most detailed entry of each group,
    not under a shadow/collision node); without LOD groups the largest mesh whose name is still unknown
    is drawn, if it is larger than all named ones; if only helper-named meshes exist, the most detailed
    one is drawn instead of nothing. The cut dune_walker sniper rifle (builds 2024-02-08 to 2024-07-10)
    names only its collision meshes `c_body` and `c_bipod` and drew as two grey boxes; it now shows its
    19,077-triangle body. Also fixes rocks, hive lord shards, cy_fleet_ship_01, the orbital dual laser
    cannon, hangar railings and others.
59. **meshes without UVs**: flat-coloured meshes with no UV set (level markers such as the weapon
    spawner markers, editor gizmos) were skipped, so those units had nothing to draw. They now load with
    UV 0,0 and draw in their material's flat colour.
60. **Model Grid tabs**: the grid's units are split into tabs, and only the open tab renders: Units, Levels
    (terrain stamps: the unit file carries terrain data), Buildings & large (a /buildings/ path or shown
    meshes at least "Large from" metres across, 20 m by default), Armour and Capes (whole kits on a body,
    Kit Assembler renderer, bigger tiles), Vehicles (vehicles with their mounted parts and default skin,
    bigger tiles) and No view (units whose tile cannot show anything, grouped by why: no meshes, only
    collision/shadow meshes, meshes without positions/normals, dev geometry group, or the render error).
    Which tab a unit belongs to comes from a background read of the unit files (`previews.ProbeUnit`), no
    rendering. Follow selected switches to the tab of the selected file (an armour piece to its kit, a vehicle
    part to its vehicle). A click on a kit or vehicle tile opens it in the Kit Assembler; a kit tile also lists
    the sets that share a piece with it, so the Kit Assembler's set dropdown shows (the clicked kit picked). Mesh choice: item 58;
    No view reasons: item 57. Assembly tiles are framed on every part (they showed only the turret). `gridharness -classify` prints every unit's tab
    reason (`CLASSIFY_MESHES=1` lists meshes and LOD groups).
61. **animation clips with hashed float tracks**: extended entries of subtype 7 (a float key on a track
    named by hash: the track index sits in the bone field) stopped the decoder, so clips that have them
    (e.g. cha_warrior_big task_scavenge_01_enter/_exit) did not load. They now decode, and the JSON export
    lists them as `{hash_track, value}`. Every clip is stored twice in the file (the copy's size field is 0);
    that is how the game stores them in every build since launch, not damage.
62. **skinning with the skin's own bind pose**: meshes now skin with their skeleton map's inverse bind
    matrices, which are in the space of the mesh's own vertices, instead of the inverse rest pose of the
    nodes. In 2026-12-08 the diver (avatar_helldiver, now 91 bones) moved its body mesh node off identity
    and binds 18 nodes in another pose, so a seated diver (combat walker, other vehicles) turned into
    "noodles". Each preview mesh samples with its own map (`SampleMesh`); the glTF export writes unit-space
    inverse binds (`unit.Info.SkinInverseBinds`). Nodes a map does not bind keep the rest pose.
63. **units without materials, and skinned wireframes**: a unit whose meshes map no material at all (the
    drilling charge, 23 units in 2026-12-08) draws with the fallback material instead of a wireframe only,
    and the wireframe follows the playing clip (the wireframe shader skins like the object shader).
64. **animation checks and names** (cmd/tools): `animcheck` decodes every clip of one or more archived builds
    and lists decode errors, trailing bytes, bad sizes and lengths, bones out of range, keys past the end
    (timestamp markers may lie there), unsorted keys, bad rotations and non-finite values, and compares
    with a baseline run (`-baseline`): the regression check for decoder changes. `animnames` tries
    candidate folder and clip names against unnamed clips, exact 64-bit hash matches only (7 names added).
65. **gridharness clips**: `gridharness -assemblies <entity> -clip <animation path> -at <seconds>` renders a
    Kit Assembler assembly with a clip on its base, the camera framed on the rest pose, to check offline that
    parts follow the body. Opt-in archive tests: `FD_ARCHIVE=<store> FD_BUILDS=<labels>` runs
    `TestRiderSkinArchive` (seated diver stretch) and `TestAssemblyFollowArchive` (`FD_ASSEMBLY`, default
    combat_walker: the body keeps its size and every arm socket stays on it through each clip).
66. **Kit Assembler parts follow the clip**: a mesh's instance matrices went to the GPU only when its number
    of instances changed, so a part on an animated attach node (the combat walker's arm pods, the hulk's guns
    and flag) kept its first frame's placement while the body played. They are sent whenever they change.
67. **seated divers keep the vehicle's visibility masks**: materials of one kind share a shader program, and
    `hasVisibilityMasks` was set on it once at load; loading the diver reset it, so the vehicle's start-hidden
    damage and cable pieces showed. It is set on every draw, like the masks themselves.
68. **gridharness frames**: `-twoframes` (with `-clip`) draws the clip's start and then `-at` on the same scene,
    as the interactive preview's later frames (a one-frame render never showed item 66). `-rider <vehicle>`
    draws a vehicle, seats a diver (with `-clip <diver clip event>` both play their clips), draws again and
    prints what changed in the vehicle's draw state; `-noseat` plays the vehicle's clip alone. The assembly
    archive test also reads built-in entity data (`FD_ENTDATA=<entities-<build>.bin.gz>`).
69. **geometry-group meshes the unit does not list** (upstream bug): a few units keep their meshes only in a
    shared geometry group and list none themselves (`hellpod_delivery_system`, `robotics_module_hellpods`). Their
    meshes had a zero box, so the camera framed a point and could not move, and were drawn without their bone,
    so `robotics_module_hellpods`' hellpod reference model (bone `g_ref`, scaled 100x) was a 2 cm yellow blob.
    Such meshes are now placed by the bone named like the mesh (preferably under `game_mesh`, as the glTF
    exporter does) and framed and measured by their vertices. `hellpod_delivery_system` really is only its
    grey `c_culling` box (a 37 m culling volume) plus bones the hellpods hang from.
70. **flesh materials that are their own shader**: a material with no base material is a base shader itself;
    the preview now treats it as its own base. The Elite cyborgs' skin (`cyborg_elite_body_bullet`, used
    directly by the rusher and as the base of the female elite's skin) draws with the flesh shader instead of
    white, and any unknown shader with the flesh textures (`index_emissive`, `lut_color`, `nar`) does too.
71. **energy shields**: materials on the game's shield shaders (`uber_shield_base`, `uber_shield_base_skinning`,
    `energy_shield_base`, `energy_shield_base_illuminate`, `energy_shield_simple_impact_base`, `shield_ring_base`:
    Illuminate exomechs, gates, landed ship, directional shield, Sting armour kits, the shield bubble meshes)
    draw as a see-through glow in the material's own colour: brightest at the rim, broken up by the material's
    own scrolling noise and normal textures (the hex pattern on the bubble shields). Drawn after the opaque
    scene with the see-through pass (item 47), premultiplied blend, no depth writes. "Energy shields" toggle in
    the lightbulb popup and Preferences (on by default; off hides them). Grid tiles of shield-only units no longer
    fall back to a wireframe. An approximation: no hit ripples, intersection glow or health colours.
72. **sky background**: the lightbulb popup and Preferences have a "Sky" picker that draws a sky behind the
    interactive viewport (not the Model Grid tiles), turning with the camera. Helldivers 2 builds its mission
    skies procedurally (atmosphere, cloud and space backdrop shaders), so there is no sky picture per planet;
    the choices are the engine's own equirectangular skies from the data (`midday/skydome`, the skydome_map of
    its two shading environments, and the editor's `sky_neutral_blue`), tone-mapped from HDR.
73. **sound for videos**: the video preview plays sound in sync (the picture follows the sound's clock), with
    a sound picker, mute (M) and volume. Sources: the video's own Bink audio tracks (Bink 1 .bik, e.g. the
    2024 ship ads; copied into an audio-only Bink 1 container by package `bink` and decoded by FFmpeg), and
    Wwise sounds. Newer builds keep no sound in their videos (8.0.0: 3 of 191 have a track) and nothing names
    the Wwise sound, but the ship ads and news have a sound of exactly the video's length in the
    `content/audio/<language>/cutscenes` bank (package `videosound`, which reads bank HIRC sources and .wem
    headers; "Search all sound banks" widens it). Bink 2 pictures still can't be decoded (no FFmpeg decoder):
    the preview shows the video's details and plays the timeline and sound. Bink 2's own audio tracks are
    "Bink Audio 2", which FFmpeg also can't decode; they are listed as such. Also: the CLI's `video` type alias
    and `--video-format bk2` cover `bik` too (raw .bik export was impossible), and without FFmpeg the CLI falls
    back to raw video and wav audio (it set an invalid format). `cmd/tools/videoaudio` reports videos, length
    matches and Wwise event-name checks for a build, and `-find` runs the preview's search.
74. **more energy shields**: two shield shaders with no known name (the Illuminate champion's hand shield
    `il_champion_shield` and the mothership objective's dome `il_mothership_shield`) drew plain white; they now
    use the shield glow of item 71. Any material that carries the shield-only `shield_id` setting is also taken
    as a shield, so renamed shield shaders in later builds still glow. Shield shaders that name their slots
    `color_01` / `texture_map_01` instead of `color` / `noise_map_01` (the champion shield) are read too.
75. **Patch Exporter add-on** (Tools > Patch Exporter): hands the files ticked for export, the cut content
    ticked for export (each from its first or last build, or the open one) or the file in Preview to the
    separate Patch Exporter program (repository `Norftech-HD2-Patch-Exporter`, downloaded under Extensions or
    placed next to Filediver). It writes them, with the materials, textures, bones, state machines and
    animations they use, into one archive in the game's own format (`<archive>.patch_N` plus `.stream` and
    `.gpu_resources`) in the export folder's `patches\<time>` folder, or as a folder that opens in Filediver as
    a game folder (`data\9ba626afa44a3aa3` plus the build's type library, entity and armour kit tables in
    `data\game`, so old models get their own visibility masks and mounts). A game folder without `data\game`
    now opens too, and an unreadable build info file is only a warning. With an archived build it can leave out what the newest build already has, so
    a patch only adds files. The exporter only makes files and refuses to write into a game install; copying a
    patch into a game is up to the user.
76. **Model Grid: Decals, level files and Everything else** (Tools > Model Grid): a **Decals** tab shows
    the build's decal sheets, every texture a material uses in a decal slot (such as `decal_sheet`) or
    of a decal shader material, found by hash so no names are needed (placeholder "dummy" textures
    left out); a tile's tooltip names the models that use it and clicking it lists them all (click a
    model to open it). The **Levels** tab now also shows the `.level` files (whole stamps and large
    prefab sets, drawn with every unit, SpeedTree plant and prefab they place) next to the terrain
    stamps. **Everything else** has what the viewport can show and no other tab has: prefabs and
    SpeedTree plants. These tabs follow the Browser's results and the tile filter; the decal tab lists
    a sheet when it, or a material or model that uses it, is among the results. Command line:
    `go run ./cmd/tools/decals -data <data folder>` lists the decal sheets and their models.
77. **Cut content downloads** (Tools > Cut content downloads), companion mode: with BuildArchiver
    (`BuildArchiver.Cli`, repository `Norftech-HD2-Archive`) and the Patch Exporter next to Filediver,
    pick cut assets from the cut-content list that ships with Filediver (names and hashes only) and a
    build (each file's first or last build, or one build), then **Download** (BuildArchiver signs in
    with your own Steam account and fetches only the parts of the game that hold those files and what
    they use, into a download folder that "Open in Filediver" browses) or **Download as patch** (the
    same, then the Patch Exporter writes them as `<archive>.patch_N` or a plain archive into the export
    folder's `patches\<time>`). "Sign in to Steam" opens BuildArchiver in its own window for the
    password and Steam Guard code; Filediver never sees them. Filediver ships the list of game builds
    (Steam depot manifest ids) for BuildArchiver; it adds newer ones when you sign in. Nothing is
    copied into a game install.
78. **Cut content export takes what the files use**: "Export ticked cut files" also exports, from the
    same build, the files the ticked ones use (materials, textures, bones, state machine, animations,
    geometry group, same-name physics; a level's or prefab's units, plants and prefabs; a SpeedTree
    plant's materials), all the way down, cut or not ("With what they use", on by default). The
    closure is package `stingray/deps`, the same one the Patch Exporter follows.
79. **Game Stats: add a new build to your history**: when the opened build is newer than the stats
    history that ships with Filediver and you have a table key (`FILEDIVER_HD2_KEYFILE`), "Add to my
    stats history" saves that build's stats (values only, no tables, no key) as
    `<label>.cat.gz` in Filediver's data folder (`stats-builds`). They are added to the build slider,
    compares and every stat's history on each start, so a game patch can be followed without a new
    Filediver. A Filediver whose history already has that build skips your copy.
80. **Choose the table key file in Game Stats**: when a newer build's tables are sealed, Game Stats
    shows "Choose key file..." The file is checked, and only its path is kept in Filediver's
    preferences (`TableKeyFile`); on later starts it is used when `FILEDIVER_HD2_KEYFILE` is not set.
    The key itself is never copied.
81. **Cut content downloads: one patch from many builds**: "Download as patch" downloads each build's
    files with BuildArchiver, then writes ONE patch (or plain archive) in a single patch exporter run,
    each file (and what it uses) from its own build ("@build" list entries). A plain archive is a game
    folder (data\ with data\game\ and the tables of the build most files come from), so "Open the
    plain archive in Filediver" opens it directly; "Open the download folder at build" picks a build.
82. **Kit Assembler: one colourway at a time**: a few armour set ids hold a whole family of kits
    (B-01 Tactical's starter set: 38 kits, 11 armour colourways, 20 helmets, 7 capes; FS-05's set: 8
    helmet colourways). "Assemble in Preview" loaded all of them on one body and crashed. Now a kit
    is assembled with at most one kit of each other type: the one with its name, else its DLC id
    (a colourway's armour and helmet share one); in such a family set other colourways are left
    out. Each colourway is its own entry in the set dropdown (with its kit id), and a piece shared
    by two kits is loaded once (`datalib.KitPartners`).
83. **Game Stats patch notes**: "Print patch notes..." next to the filter writes every stat that
    changed from the compare build to the shown build to a file that reads like the wiki's balance
    notes ("Durable damage decreased from 120 to 60 (-50%) ▼ worse"), grouped by stratagems, weapons,
    armour, enemies and so on, with new and removed items. **Markdown** (.md) or a self-contained
    **web page** (.html: better/worse colours, a filter box, light and dark mode; opens in any
    browser), remembered in the preferences. Options: one section per patch in between (newest
    first, builds without changes left out) and stats that are only new to an item (off: those are
    mostly fields a patch added to a table). Unnamed fields follow the window's toggle; the same
    "unlimited" sentinel the tables use (4294967295) is written as "unlimited". Also on the command
    line: `gamestats notes [-from L] [-to L] [-each] [-newstats] [-unnamed] [-out file.md|.html]`.
84. **Kit Assembler crash fix**: "Assemble in Preview" on an armour set right after starting, before
    any other file had been previewed, crashed ("Missing EndTabBar()" after a nil map write in the set
    loader). The preview now makes its node map itself, skips the Helldiver skeleton and state
    machine if the avatar unit can't be read, and ignores an empty set list.
85. **Used in** (Tools > Used in, or "Used in" in the Metadata window): for the file picked in the
    Browser, every file that uses it, each one unfolding to its own users (a marker unit leads to the
    prefabs that place it and the levels that place those). Read from every unit (bones, state
    machine, geometry group, materials), material (base material, textures), state machine
    (animations, with the state's name), level (placed units and prefabs with their object names,
    embedded prefabs, plants, particle effects, material overrides), prefab (units, nested prefabs),
    SpeedTree plant (materials) and package (every file it loads). The index is built in the background the first time (a
    second or two on 8.0.x) and saved per build in the user cache folder (`filediver\used-in\`). Also shows the
    archives that hold the file, and for ship videos and the cutscene sound banks the video -> voice
    line -> subtitles -> Wwise event links found in the 8.0.1 VideoFlowSettings table (seed in
    `stingray/usedin/video_links.tsv`). "Search every file" reads every file's data for the 64-bit
    name hash, for references no reader knows (entity data, settings). Package `stingray/usedin`;
    command line: `cmd/tools/usedin -g GAMEDIR -n NAME [-t TYPE] [-d DEPTH] [-s] [-c index.gob]`.
86. **No ScriptsDist popup at start**: the "Missing or out of date extensions" popup no longer
    lists ScriptsDist (the upstream .blend export, frozen in this fork in favour of glTF), so it only
    opens when FFmpeg is missing or out of date. ScriptsDist can still be downloaded and used from
    Settings -> Extensions. (Since 261 an outdated copy opens it too.)
87. **Cape emblems and gradient**: capes now show their emblems, stickers and colour fades. Each cape
    kit's `cape_lut` has a row per colour region (the row the id mask picks; a short LUT leaves the
    higher regions plain). Column 3 is a tint that the region fades towards by `cape_gradient` (top to
    bottom, inverted when its strength is negative); columns 4-6, 7-9, 10-12, 13-15 are four emblem
    layers (where on the cape, which part of the shared `decal_sheet` atlas with rotation and zoom,
    on/mirror), drawn on the outside of the cape and cut at half alpha. Layers with c.y 0, the
    template placement or a placeholder atlas are off. Emblem maths after the fork's Blender cape
    shader (`create_cape_layer`); the on/off and gradient rules were checked against the wiki's cape
    renders. Not done: the stitching/overlay columns 0-2. There are two cape meshes: `medium_cape`
    (every kit without a unit of its own) and `shock_trooper_cape` (5 kits); different cape shapes
    come from each kit's alpha mask.
88. **Video sound from the game's video table**: the video preview now picks a video's sound from the
    game's own video flow settings (`generated_video_flow_settings`) before the length search of item 73.
    `videosound/pairs.tsv` holds only the derived ids (build 8.0.1, 2026-12-10): per video its table id
    (thin hash of the base name), the Wwise start/stop events, the ad's voice line id, the stored event
    length and the .wem sources. The table and its key are not part of Filediver. Segment sounds are exact
    (the table's sound keys resolved through the game's `hash_lookup`, whose keys are the thin hash of the
    lower-case Wwise name); ship ads carry only a voice line id, so their event is the cutscene event of
    the video's stored length (13 of 15 ads; ad_fl_cover_a and ad_fl_realoading_a have no such event). Each
    event is followed to its sounds (Event -> Play actions -> containers -> Sounds, `wwise.Hirc.EventSources`).
    The sound picker lists them first as "Game table: ..." with a tooltip saying how sure the pair is.
    Sound bank and stream previews label a sound that belongs to a video ("sound of video ..."). The two
    unnamed table videos (0x0ee8e3d3, 0xe8fc297b) are placed by file hash, as they are the only unnamed
    videos of their sound's length. `videoaudio -pairs` checks every pair on a build and lists the
    unnamed videos. 25 video base names that are ids in the video tables, and 6 Wwise state names checked
    by both hashes, are added to `hashes/thinhashes.txt`.
89. **Lean downloads: what the download holds, and its size up front**: when Filediver opens a
    build that BuildArchiver downloaded lean (Tools > Cut content downloads, or BuildArchiver's own
    Lean download), the folder has every table of contents of the build but only some files. The
    browser then shows **Only what this download holds (N of M files)**, ticked: it lists only the
    files whose every part is in the folder; untick it for the whole build. With `lean-sizes.tsv.gz`
    next to Filediver (made by `patch-exporter sizes` on a full archive; sizes and build names
    only), Cut content downloads says **about how many MiB** the ticked files take before you start.
90. **Game Stats on its own (`hd2stats`) and a Videos group**: the Game Stats window moved to
    `cmd/internal/statsview`, shared by Filediver and a new small program `cmd/hd2stats` that is only
    the stats: bundled history of every archived build, compare, history of each stat, patch notes,
    "Add to my stats history" (same folder as Filediver's), and File > Read a game folder for a build
    newer than the bundle (your own key file, path only). Filediver's window is unchanged. Game Stats
    gains a **Videos** group from the video flow settings table (what the ship's screens play): one
    item per video segment with its video, random video playlist, voice lines (text in the tooltip)
    and start/stop sound keys; the stripped 8.0.x segment is named by offset (marked ?).
91. **Legacy animations play on the right bones**: two preview bugs made clips play on the wrong
    bones, worst in the release-day builds (the hellpod ammo_rack and weapon_rack flew apart).
    (1) A node missing from the unit's .bones file kept its node index as its bone matrix slot, and
    that index could be another node's .bones index, so both wrote one matrix and meshes followed the
    wrong bone. Such nodes now get slots of their own after the .bones entries (`unit.SkinSlots`),
    in the mesh loader, the animation player and the skeleton overlay alike. (2) Meshes from a
    geometry group were always skinned with skeleton map 0; they now take the map the unit's own
    mesh table gives them (as the glTF exporter already did). Before 2024-03-06 the weapon rack's
    main mesh used map 3. `cmd/tools/legacyanim` checks one unit (nodes, slots, clashes, bind space,
    clip fit) or scans a build; `gridharness -rider <unit> -noseat -clip <clip> -at <s>` renders any
    unit with a clip. Item number may move when merged with the 85-88 batch.
92. **Post-processing** (lightbulb popup and Preferences, "Post-processing"): an optional stack for the
    interactive preview in the spirit of the old ReShade presets: ambient occlusion from the depth buffer,
    bloom on bright parts, a filmic tone curve (Narkowicz's published ACES fit) or a soft one, exposure,
    saturation, contrast, warmth, vignette, sharpening and edge smoothing. Presets Off (default),
    Game-like, Cinematic, Clean and Custom (sliders, saved in preferences). Own shaders, no ReShade code.
    Off leaves the render loop as it was; Model Grid tiles never use it. When on, the scene draws into a
    float framebuffer, so colours above white survive for bloom and the tone curve.
    `gridharness/postcheck` draws a made-up scene with every preset (no game data needed).
93. **Sky spheres in levels**: levels place their sky as units from `content/art_shared/skydome/` (the
    dome `skydome_custom` / mesh `g_skydome`, and planets, moons, rings, suns, asteroid belts). Drawn as
    placed they were big spheres in the middle of the map that hid it and pushed the zoom far out. New
    "Sky spheres" picker (lightbulb popup, Preferences): Sky mode (default) hides the dome (the Sky picker
    of item 72 shows instead) and draws the sky objects around the camera, behind the level, like the
    game's sky layer; As placed (as before); Hidden. Sky units no longer set the level's zoom limit or
    auto zoom. Found by unit name, mesh `g_skydome`, or a material under that folder. Single units always
    draw as placed. The game's procedural atmosphere, cloud and space backdrop shaders are not done.
94. **Ambient critters**: the small environment creatures (swamp bugs, alien dragonflies, jellyfish;
    units 0x061753428e6f30fb, 0x0ad970cdb4e5a474, 0x111548924cf2d5e6, 0x1362c746175b423b) use the effect
    shaders `alien_dragonfly_mat` and `m_jellyfish_base`, which drew as solid grey. They now draw half
    see-through like in the game, blended after the opaque scene: opacity from the data texture's alpha
    (`use_data_tex`) or the albedo's brightness (`luminocity_exp`, `lum_min_remap`), glow from
    `emissive_mult`; jellyfish as a cool glow masked by their data texture. A look-alike built from the
    material settings, not the game's shader. Always on (not tied to the glass toggle).
95. **Render sweep, white materials**: `gridharness -matsurvey` (no GL) reads every unit's materials and
    lists which preview shader each gets, and the plain-fallback ones that draw pure white, grouped by base
    shader with their texture slots (2026-12-10 build: 249 white materials; most are collision/shadow
    helpers the preview never shows). The fallback shader now tries a few last-resort colour slots when no
    usual one exists: `texture_map` / `texture_map_<hash>`, `emissive_map` (ship screens and terminals),
    `basemap_lowlands` (planets and hologram planets), `biome_a_*` (moons), `base` (eyes). Materials that
    had a colour before are unchanged. Effect shaders (volcano plume, waterfall, thrusters, fog planes,
    scope lenses) are still listed, not drawn.
96. **Sky pieces and level tiles in the Model Grid**: sky planets and moons (`isosphere_planet`,
    `isosphere_moon`, `asteroid_moon`) keep a 2 cm mesh on a bone scaled 100x (the game sizes them in its
    sky shader), so their tiles framed a 2 m sphere around the 2 cm model and showed a dot; framing now
    uses the bone the mesh is drawn with when the two scale more than 4x apart. The editor's stand-in
    dome `core/editor_slave/units/skydome/skydome` counts as a sky dome in level view, and Model Grid tiles
    of levels leave sky units out of the framing. A level tile loads every unit the level places on the
    GUI thread, so level tiles are now drawn only once clicked ("Level (click to draw)"); the Levels tab's
    "Draw all level tiles" switch draws every visible one as before. Prefab and SpeedTree tiles are unchanged.

97. **Kit Assembler: cape on/off**: an armour kit lists its cape mesh (`medium_cape`, or `shock_trooper_cape`
    for a few sets) as a cape-slot piece. Assembled kits now put cape-slot pieces in a "Cape" group of their own
    (Object Hierarchy: Any / Stocky / Slim / Cape), and the Kit Assembler's "Show cape" checkbox hides or shows it at
    once; the choice holds for later assemblies. Only one kit's cape is loaded per assembly (the armour's
    first; two helmet kits list a cape too, which could put two capes on top of each other).

98. **Kit Assembler: capes in assembled kits**: the cape of an assembly now takes a cape kit's colours
    (base colours, gradient, emblems as in the cape preview, FORK.md 87). Four sets have a cape kit of their own
    (same set id): it colours their cape by default. The "Cape colours" picker puts any cape kit of the build
    on the cape at once (the armour still decides the shape) and stays for later assemblies; "Select set
    files for export" then adds that cape kit's textures. Assembling a cape kit on its own now shows the shared
    cape mesh (it showed nothing: cape kits list no unit). `gridharness -kitset` renders assemblies
    (`ids,...` with `cId` for the cape kit; `;` between pictures) from behind and in front.

99. **Kit Assembler: Mix and match**: a third tab puts an armour kit and a helmet kit of any sets together
    (filterable lists by name or kit id, "No helmet" / "No armour" allowed) with the cape picker's cape; "Mix from
    this set" on the Armour kits tab copies the set shown into it. "Assemble mix in Preview" loads every body type,
    each piece with its own kit's colours; the cape is the armour's. "Select mix files for export" ticks the
    mix's units and textures plus the picked cape kit's. The normal set assembly is unchanged.

100. **Bink 2 pictures (libbink2)**: the decoder part of [libbink2](https://github.com/raynorpat/libbink2)
    (LGPL-2.1-or-later, commit dc30c1c, C files copied unmodified into `bink/bink2dec/`, licence in
    `LICENSES/LGPL-2.1-or-later.txt`) is linked in with cgo. The Preview now plays Bink 2 (`.bk2`) pictures
    in-process (seeking goes to the keyframe before the frame and decodes forward), and `mp4` video export turns
    Bink 2 into H.264 MP4 through FFmpeg (pictures only; HD2's 8.0.x videos have no sound track of their own).
    Without the decoder (`bink.OpenBink2` nil) both fall back to the old behaviour. Known limit: HD2 videos are
    `KB2n`, which libbink2 decodes without its in-loop filters, so on some videos dark blocks build up between
    keyframes (Displacement_Backpack shows it; Flamethrower looks right). The Preview says so under the picture.

101. **Export everything: a readable report for every type**: a type without a converter of its own (about
    9,800 files in 25 types in 8.0.x: particles, physics, shader libraries, ragdoll profiles, IK skeletons,
    camera shakes, cloth, fonts, Wwise links and metadata, ...) now exports its raw data plus the readable
    report the Inspect view shows (FORK.md 42-46), as `.TYPE.txt` and as `.TYPE.json` for programs: decoded
    structure where a reader exists, the header as numbers, embedded text, names resolved from hashes and the
    signatures of known formats found inside. Lua and physics write the JSON report too.

102. **Export everything: real formats**: `config` and `render_config` (Stingray's compiled SJSON tree:
    input bindings, renderer setup, performance HUD) export as JSON with the keys in file order, and the
    Inspect view shows the tree (new package `stingray/config`); `runtime_font` exports the TrueType /
    OpenType fonts inside it (`.N.ttf` / `.N.otf`; the fallback font holds 7, e.g. FSSinclair, Noto Sans,
    Yoon Gothic); `mouse_cursor` exports as PNG (32x32 RGBA; the 8.0.1 cursors are white, so RGBA vs BGRA
    is unchecked); `shader_library` / `shader_library_group` add every DXBC shader inside as `.N.dxbc` for
    outside disassemblers; `wwise_dep` exports as JSON (the sound bank it links). Each falls back to raw data
    plus the report when a file does not read as expected.

103. **Export everything: Wwise metadata table**: `wwise_metadata` (one per language) exports as a table
    (`.wwise_metadata.tsv`, opens in Excel): per Wwise event its id, its name where known (Wwise ids are FNV-1
    of the lower-case name, checked against the known names: 4,941 of 10,545 in 8.0.1), maximum attenuation
    radius (`none` = unlimited), shortest and longest duration in seconds, and three flag words of unknown
    meaning. Record layout found on 8.0.1: 28-byte rows after an 8-byte header. The Browser's type filter now
    lists the types of 101-103 (and Lua, physics, entity, ah_bin, shading environments) as exportable.
104. **Video sound row fix and type filter wording**: the video preview no longer shrinks to the space right of
    the sound row when a sound is listed (a trailing "same line" left the cursor at the row's end). The Browser's
    type filter calls its last group "Raw + report only" instead of "Not exportable": since 101 every type
    exports its raw data plus a readable report.
105. **Game Stats: ids and hashes**: right-click an item's name (in the list or above its stats), or press
    "# Ids and hashes", for what identifies it in the game data: its settings table and row, type value, id
    numbers, debug name, localization ids (with the English text) and the 64-bit hashes of the archive files
    it points at, each with its name and file type tag (stratagems: payload entities, package, icons, video;
    weapons and gear: entity, unit, loadout package, encyclopedia icon; armour sets, passives, the Helldiver
    and enemies likewise). Click a value to copy it; right-click a row for decimal/hex/name copies; "Copy
    all". In Filediver, a hash that names files in the opened data gets one button per file type that picks
    the file in the Browser. A hash or id pasted into the filter finds its item. Ids are kept in the stats
    history as their own section (regenerated: 104 builds) and are left out of comparisons, patch notes,
    arrows and relinking. A stratagem itself is no file: its id, type value and debug name match no archive
    file; the hashes in its row do. Same in hd2stats. `gamestats cat` prints the names next to ids.
106. **48,061 more file names**: names from a pre-release build's own string dictionary, each an exact
    64-bit match on an asset hash of a real build (about 5,900 files of the current build, 5,700 cut-content
    files and many files that only existed before launch). Added to `hashes/cracked.txt` and `hashes/hashes.txt`
    with `addnames` (hash-checked; 98 lines whose hash did not match were left out).
107. **Collision and shadow meshes hidden by their shader**: a mesh whose every material uses the
    `m_collision` or `m_shadow` base shader is hidden by default, whatever its name. The pre-release build
    names its damage-zone spheres like real parts (`damageable_hatch`, `damageable_vent_01` on the combat
    walker's missile pod), so they were drawn as plain white balls. Still listed and can be shown by hand.
    New tool `cmd/tools/layoutprobe`: prints a unit's vertex layouts (also from geometry groups) and checks
    the decoded meshes (positions, bone indices, weights) for formats read with the wrong size.
108. **Diff against a folder**: the build diff compares the opened files with any game folder, data folder
    or version archive build ("Or a folder" row: type or pick it, then Compare). With a plain game folder
    open (a pre-release or test install) the button reads "Diff against a folder"; with an archive build
    open, the folder row sits under the usual build picker. Added, removed and changed (by part size)
    work as for builds: removed files preview and show in the Model Grid from the folder, the list copies,
    and the name guesser's "new files" take the added ones.
109. **Enum value names from debug symbols**: Game Stats and every table read through a stripped typelib
    name more enum values. After the names carried over from the 2024 typelibs, the values still unnamed
    take names from the August 2023 pre-release build's debug symbols (`dltables/data/pdb-enums.tsv.gz`,
    5,065 values of 238 enums the data typelibs know). Values renumber between builds, so a name is
    placed by order and name length between two already named values, never by number; such names are
    marked as likely in their comment. On the 8.0.1 tables that names 19 more values (stratagems, mission,
    operation and objective types); the rest of the unnamed values are newer than the symbols. Bundled
    stats history keeps its names until it is regenerated.
110. **Meshes whose groups index past their vertex count**: a mesh's material groups can share one
    vertex range and index past their `NumVertices` (the August 2023 pre-release build's SC-30 Trailblazer
    Scout sleeves, `ranger_light/torso_arm_l_male`). Those vertices were never read, so the triangles
    pointed at nothing and drew a huge wedge from the hand to the floor in Preview, the Model Grid and the
    Kit Assembler. The reader now loads up to the largest index where it stays inside the vertex buffer.
    New gridharness mode `-armorset <kit id>` renders a set as "Assemble in Preview" does (`-match`
    keeps only the units whose name contains it).
111. **281 more file names**: 220 from the pre-release build's network config (names of entities the
    tables reference) and 61 found overnight by the GPU name guesser with the pre-release words (effects,
    stamps, audio). All exact 64-bit matches, added with `addnames` (hash-checked).
112. **The pre-release build in Game Stats**: the August 2023 pre-release build (build stamp
    2023-08-08, `release/0.12.0-beta`) is the first build of the bundled stats history, before launch,
    so the build slider, Compare and patch notes go back to it (456 items: 103 stratagems, weapons,
    armour, enemies, videos). Stratagems renamed since then (`"Guard Dog"` became `Guard Dog`, `S.O.S.
    Beacon` became `SOS Beacon`, ...) keep one history: they are matched to launch by stratagem id. The
    "build:" compare picker still starts at launch (2024-02-08). Hashes the older builds were read
    without are named with today's names in every build, so a newly named file is no fake change
    (the 104 other builds gain names only; every other value is unchanged). `gamestats cat -game DIR
    -label LABEL -save x.cat.gz` saves a game folder's stats (with its own English text); `gamestats
    merge` takes `-linkids` (builds whose renamed stratagems join the next build) and `-resolve`.
113. **Packed PBR families in the 3D preview**: two texture layouts used by many base shaders the
    preview had no shader for (they drew with the plain fallback: colour and normal only) now draw
    with metalness, roughness, occlusion, glow and cut-out edges: the "nar" layout
    (`base_color_metal_map` + `normal_xy_ao_rough_map`, optional `emissive_f_stop_10_intensity_map`
    and `opacity_clip_map`: the `base_color_metallic_nar_*` props, trim sheets, posters, about 850
    unit uses on 8.0.1) and the "mra" layout (`albedo` + `mra` + `normal`, optional
    `emissive_color`: undergarments, characters, props, vehicles, weapons, about 1,200 unit uses).
    A look-alike from the slot names, not the game's shaders (`materials/packed_material.go`,
    `shaders/packed.frag`). gridharness: `-matsurvey` prints FAMILY lines (every base shader by
    kind, with sample units), `-texprobe` prints each material texture's format and channel
    min/mean/max, `-nopacked` draws with the old fallback for before/after pictures.
114. **Glow effects in the 3D preview**: 19 effect base shaders that keep their colour in settings
    (automaton eye and searchlight scanner cones, the sample beacon, thruster flames and shock
    diamonds, fake light volumes, Illuminate beams, sigils and fresnel meshes, lightning, tesla
    beams, weapon trails) drew plain white or grey. They now draw as additive light in their tint
    (`tint`, `color`, ...), brightness from `color_intensity`/`intensity`, brightest through the
    middle of a cone and fading at its silhouette (fresnel shaders: at the rim), broken up by
    their noise texture, blended after the opaque scene like the critters (always on). A
    look-alike from the settings (`materials/glowfx_material.go`, `shaders/glowfx.frag`).
    gridharness `-texprobe` also prints each material's settings (SET lines).
115. **More names**: 838 file names from the name guesser's run on the pre-release data (strategy
    swap2, every one checked against its file's hash by `addnames`) and 4 thin names cracked from
    hashes in vehicle physics and node data (`navmesh_blocker`, `vehicle_tank`,
    `interact_enter_passenger_left/right`).
116. **Every state machine exports**: blend function codes 14-30 now have names (acos, asin, atan2,
    ceil, clamp, floor, fraction, lerp, min, max, mod, sqrt, square, tan, d2r, r2d, %), in the
    order of the Stingray expression language's function table (the Vermintide 2 modding tools;
    it matches every code named before and the operand counts the game uses). 11 of 470 machines
    on 8.0.1 failed the JSON export on codes 19 (floor) and 20 (fraction): the Hunter, Stalker,
    Warrior, Scavenger and Strider, the Illuminate tripod and exomechs, ... Two more (the flamethrower, a
    bridge officer) hold a NaN animation weight, now written as null. All 470 export. The Blender
    driver for `match`/`match_2d` was never above 0 and is now the tent `1 - clamp(|a - b|, 0, 1)`.
    gridharness `-smcheck` exports every machine and lists failures.
117. **Material format version**: the first word of a material file is its format version (258 on
    2024 builds, 287 since 2025). The metadata search knows it as `MaterialVersion`
    (`? materialversion == 258`).
118. **Archived builds open from a cache**: an archived build's file list and file metadata are saved
    the first time it is opened (in the cache folder's `builds\<label>_<store id>`), as the game
    folder's already were, so opening it again takes seconds instead of half a minute (2024-02-08:
    27 s, cached 1.6 s). A cache is used only while the build's index file is unchanged; the 12
    most recently opened builds keep theirs (about 20 MB each), older ones are removed.
    gridharness `-cachedir DIR -opentime` times a load.
119. **Bridge crew animations**: two causes of broken bridge-crew clips in the Preview (reported for
    the admiral, the service technician and the logistics crew).
    - The admiral (`cha_admiral_male`) lists no meshes and no skeleton maps in any build; his body
      comes from the "ship" geometry group, which holds no skin data either. The raw vertex bone
      indices picked unrelated bones and he burst into shards when a clip played. A skinned mesh
      (4+ bone indices) of a unit with no skeleton maps now gets a guessed map: each index goes to
      the .bones node whose bone lies closest to the vertices it weights most
      (`unit.GuessSkinNodes`). Checked on the technician, who has real maps: 53 of 57 indices of
      her main body right; the misses are neighbouring bones (elbow and forearm twist, boss and
      hips), so the guess moves almost like the real thing.
    - Clips name no bones: track i drives .bones entry i of the skeleton the clip was made for.
      Male clips (generic_human, 70 bones) played on female crew (generic_human_female, 69, another
      order) bent arms backwards and pulled the head into a spike. When a clip's track count
      differs from the unit's .bones, the Preview looks for the sibling .bones (name with
      `_female` added or taken off, or `_male` taken off) with that count and drives each bone by
      the track of the same name. Works both ways (female clips on the admiral too).
    `cmd/tools/legacyanim` prints the geometry group items, the raw bone indices with their nearest
    nodes, the guess against real maps and a borrow test for map-less units.
120. **Last names from the pre-release guesser run**: the GPU name guesser's run on the pre-release
    names finished (78.8 h, 4,624 trillion guesses, 1,680 hits, all hash-checked). 96 of them were
    not in Filediver yet: weapon and throwable materials, diver emote and armory pose clips, wound
    painting object-space maps, space and objective effects.
121. **Animation scanner**: gridharness `-animscan` plays every unit's state machine clips on its
    drawn meshes (as the Preview picks them) at `-samples` times per clip, skins the vertices on the
    CPU as the Preview's shader does and measures how far mesh edges stretch past their rest length
    (ANIM line per unit and clip: share of edges over 2x, longest stretch, size growth, worst time,
    track count against .bones, retargeted, additive, NaN; ANIMUNIT line per unit, with map-less
    skins and track mismatches). Calibration: the admiral before FORK 119 tears 16% of his edges, after
    it 0.1%; a deep crouch (welding) stretches about 2% at the knees and hips. `-nofix` scores the
    drawing without the FORK 119 fixes. No window needed (runs before any rendering), so it also runs
    as a Windows build. It works clip first, like the Animations window's Play on list: every
    animation file of the build is played on up to `-users` units (the unit of its folder first, then
    the units whose state machine plays it); clips with no such unit are listed (NOUSER). Besides the
    share of edges over 2x it counts streaks, stretched edges longer than 5% of the unit's size; 10
    or more mark a clip broken. The first version passed the Bile Titan's aoe attacks (a few huge
    torn triangles, 2.9% of the edges, ten times any other titan clip). The verdict column reads
    torn (300 streaks or more, over 5% of edges, or NaN), suspect (10 or more) or ok; seated and
    deep-crouch clips stay under about 150, visible tears run from hundreds to thousands.
122. **Meshes a unit does not list**: a geometry-group mesh missing from the unit's own mesh table
    (generic_human's g_mannequin, generic_human_female's g_body_old) skinned with map 0, another
    mesh's, and tore into shards on nearly every crew clip. It now gets the guessed skin of FORK 119.
123. **Bones keyed in an ancestor's space**: the Bile Titan's six aoe attacks key its four upper legs
    against root rather than their parent boss, so the legs stay planted while the body rises. Posed
    under boss they flew about 9 m off and tore the torso into streaks (about 5,500 per clip in the
    scanner). Nothing in the clip says so; the Preview now checks each track's first key: one that
    misses its rest pose under the parent by more than 10 cm and fits it under an ancestor (up to
    three levels up) within 1% is posed under that ancestor for the whole clip. The aoe clips scan
    at 16 streaks, like the titan's other clips. legacyanim `-detail` prints these fits, `-dump`
    writes the raw clip and .bones.
125. **Helldivers 1**: Filediver opens the first Helldivers game (2015, Steam app 394510). Settings >
    Game switches between the two games and finds each in the Steam library; the CLI takes the game's
    folder with `-g`. The game is read only and has no tables, so what needs Helldivers 2's tables
    (Game Stats, planets) stays empty.
    - *How it works*: package `stingray` lists the bundles (`hd1_edition.go`) and package
      `stingray/hd1` rewrites each file in Helldivers 2's layout as it is read, so the rest of
      Filediver works as it does for Helldivers 2: units, materials, textures, animations, state
      machines, bones, levels, packages, texts, shading environments. One material file holds the
      materials of a whole unit; they show up as `unit#slot`. Language and other variants of a file
      show up as `name#variant`.
    - *Preview and export*: materials have their own shader (`shaders/hd1.frag`, a look-alike) and glTF
      materials (`extractor/material/hd1.go`). Parts without skin weights hang from their bone in
      exports. Lua is LuaJIT 2.0 (`inspect/luajit.go`), sound is Timpani (`stingray/timpani`, Ogg
      Vorbis or wav, with play buttons in the preview).
    - *Names*: `hashes/hd1_names.txt` and `hd1_thinnames.txt`, found from nothing but the game's own
      files and guessing: 2,636 of 7,184 names, most models and levels but few of the models' textures.
    - *Not read*: level flow, paths and themes.
    - *Tests*: `HD1_CONTENTS=<game>\contents go test ./stingray/hd1` converts every file of an
      installed game. `cmd/tools/hd1index` lists the files of a game folder.
    - The Blender importer gives each mesh of a copied unit its own materials (`mesh_materials`) and
      accepts state machine layers without a default state. Exports work with an older importer, too,
      but copies of a unit in a level then keep the first one's materials.
    - Filediver no longer stays black on a screen that reports no refresh rate.
126. **DXT3 and transparent DXT1 textures** decode (both were errors; Helldivers 1 has some).
    The CLI's `-T a,b` matches files of any of the types (it matched none).
127. **The games are found more often**: Steam's list of what is installed in each library lags behind a
    new install, so package `steampath` (`FindApp`) also looks at the library folders themselves, at
    Steam's app manifests, at the usual library places and next to the other game. If Helldivers 1 still
    isn't found, Filediver asks for its folder. Used for both games.
128. **Kit Assembler for Helldivers 1**: 22 armours, 24 helmets, 41 capes and the two perks that show
    on the body, with the game's own names. The game has no kit tables: its LuaJIT settings scripts
    are run by a small evaluator without any access to files or the system (`stingray/hd1/script`), and
    `stingray/hd1/kits.go` reads the lists. Sets pair the pieces of one name, or those that are
    unlocked together. Capes are models of their own, so the cape list swaps the model. "Mounted
    parts" has vehicle guns and upgrades, exosuit arms, the cyborg boss's weapons and every weapon,
    grenade and backpack on a dressed Helldiver. Kit ids are made up: 1xx armour, 2xx helmet,
    3xx cape, 4xx heavy armour, 5xx all terrain boots, each with the number in the game's list.
    Also for all units of Helldivers 1: meshes without a known name are drawn (the preview
    left them out next to named ones, so armours had no suit and turrets missed parts), decal boxes
    and damaged versions start hidden (Object Hierarchy shows them), and surfaces seen from behind are lit.
129. **Helldivers 1 diver animations**: every armour, helmet and cape of the first game plays the
     player character's 367 clips, in Preview, in the Animations window and in the model export (with
     "Enable animations"). The game animates an invisible stand-in and hangs the outfit onto it, so
     Filediver gives each piece the stand-in's skeleton, and shows the stand-in in the starting outfit.
     Characters and elites that share a skeleton with a sibling (admiral, engineer, scientist, ...) get
     its clips the same way. Bones that the game moves by physics (capes) keep their rest pose.
     Clips without a known name are labelled with the events that start them. The Animations window
     seats divers on the bike, APC, tank destroyer, exosuits, manned turret and dropship, with the
     seats, enter and exit clips from the game's own settings. Also fixed, for both games: a diver
     seated in Preview had no textures. (`stingray/hd1/diver.go`, `restpose.go`, `clipnames.go`,
     `extractor/vehicle_scene/hd1.go`.)
130. **Helldivers 1 fonts**: `font` files show text in the font (type your own) and all its characters, and
    export as a BMFont `.fnt` with a `.png`. Reader: `stingray/bitmapfont`.
131. **Helldivers 1 particle effects** play in the preview, with pause, speed and a list of their parts that
    links to materials and models. `stingray/particles` reads the files (all 492 in the game) and simulates
    them. Approximations: vector fields are made up, nothing
    collides, and heat haze, lights and models are only listed. The "Data and names" view and the exported
    report show every value of an effect or font.
132. **Tools with Helldivers 1 open**: "Used in" knows what particle effects and fonts use (its index is
    built anew once), and the Patch Exporter says that it only writes Helldivers 2 archives.
133. **Helldivers 1 materials as the game draws them**: a material shows the name of its shader, and is
    solid, cut out, see-through or glowing accordingly (`stingray/hd1/shaders.txt`, made from the game by
    `stingray/hd1/generate/shaders`; also used for particles and by the glTF/Blender export). Gloss and
    specular strength were swapped and are now right, and tint, edge light, self illumination, specular
    and detail maps, and snow laid on top are drawn. All material settings and textures have their names.
    Not drawn: cloaking and decay, which only the running game turns on (more in 250). Names:
    3,059 more files and 1,031 short names found by the guesser and in the game's shaders.
134. **Planets window and hd2planets** (Tools > Planets, or `hd2planets` on its own; both are
    `cmd/internal/planetview`): the game's planets as the ship's hologram table draws them, as a globe
    to turn, with the holotable itself under it if wanted (`previews/embed_scene.go` draws a unit into
    another window's scene). A port of the `mission_planet_hologram` material's own steps: 26 planet
    types, read from the opened game files, for all 438 entries of the planet table, not only the
    ones the live game offers. Region borders (512 regions a layout, 11 layouts), 212 cities, names,
    latitude and longitude lines.
    - *Flat maps* of the same surface: Euler spiral, orange wedges, Mercator, central cylinder,
      azimuthal equidistant and nine more, each around any place (drag, or "Go to city"). Most
      formulas are the flatsphere library's (MIT, `LICENSES/MIT-flatsphere.txt`); its Mollweide
      (0.2.1) is wrong and its Robinson mixes units, so the first is our own and the second left out.
      `planetview_test.go` checks round trips and areas.
    - *Where the data comes from*: planet names, region layouts and city names and sizes are bundled
      (`data/`, from the 2026-12-10 build's settings tables). City spots: Super Earth's are checked
      against known places, Cyberstan's are stored in the game files, all others are worked out with
      the game's own placement steps and not compared in game; the window says which.
    - `hd2planets -game DIR -planet NAME -picture out.png` saves a view and quits (see `-h`);
      `HD2_GAME_DATA=DIR go test ./cmd/internal/planetview` reads all planet types.
135. **Upstream's newer names**: names from upstream Filediver that this fork did not have yet: 1,484
    file and other 64-bit names, 3,229 numbered sound files and 1,073 thin names. 1,094 of them name
    files of the 2026-12-08 build that had none; the rest came without the hash they were found for
    (states, level objects, bones, other builds), so they are taken on trust. Found by Payton
    Rogers (paytonrog; 685 and 376 of the first and third group) and Ryan Sims (ryanjsims; most of
    the rest), from upstream master 5efb551, pull request #353 and two of ryanjsims' branches
    (upstream's BSD-3-Clause licence).
    Three file names of ours were chance matches and give way to upstream's: a tutorial dummy
    projectile, a concrete damage decal and a Cyberstan extraction objective. Where two thin names
    share one hash, the fork keeps the one it showed before. `addnames` now takes names with a colon
    (`volumetric_clouds_raymarch:quality_high`).
136. **Health data and broken sound files**: `HealthComponent` was one byte longer than the 8.0.0
    tables, so an entity's health data could not be read (all 524 entities that have it); it now has the
    table's size, and a test checks it. Only the entity dump tools read health this way; Game Stats was right already. Sound
    banks and streams whose chunk sizes run past 4 GiB are refused as broken
    instead of wrapping around (vefose's fix, upstream pull request #344, BSD-3-Clause).
137. **Upstream master merged** (5efb5518, 44 commits by Ryan Sims, Darwin, xypwn, Payton Rogers and
    vefose, BSD-3-Clause). New from it: **texture baking** (the oven button above the preview saves the
    colour, normal and AO/roughness/metal of armour, helmets and capes as PNG), the new background task
    code, locks around the shared texture data, the toolbar with icon buttons, the detail scale of armour
    taken from the material, MP4 export on Linux. Kept ours where both had changed the same thing: the
    lighting, the cape drawing (upstream's `cape_lut.frag` is not used), mesh picking, tangents per
    vertex, how a cape kit lists its data. Changed in the baking code: a hidden or missing part no longer
    stops the bake, pieces that share a mesh name get their own files, errors are shown, the bake copy of
    a material is freed and follows texture overrides. Collars and water collectors are no longer hidden
    as "collision" meshes. `gridharness -bake DIR` (and `-bakeflip`) bakes kits offline. Known limit:
    values changed by hand in Material Settings are not in the bake.
138. **Bare skin on armour**: the arms of PH-9 Predator, PH-56 Jaguar, IE-57 Hell-Bent, PH-202 Twigsnapper
    and RS-40 Beast of Prey drew solid black, because the preview took a black dummy texture for the
    skin's colour. Skin (base shader `skin_human_simple`) now takes it from the game's own table
    (`color_roughness_lut`, one layer per skin tone) with normal map, gloss and occlusion. Previews and
    tiles show the files' default, the first tone; the Kit Assembler has a **Skin tone** picker for these
    armours, in the set and the Mix and match tabs. Skin is also in the texture bake now.
    `gridharness -skintone N` draws a tone offline. The game's shader darkens the table's colour as well;
    that step is off here (tick `game_under_skin_mix` in Material Settings), as it pulls the tones together.
    The table is read as display colours, like the armour and cape tables (judged by eye, not proven).
139. **Audit fixes before v42**: downloads (self-update, extensions) kept neither the last bytes when a server
    sent them together with the end of the file, nor a clean folder after a failure; a self-update that
    cannot put the new program in place puts the old one back; archives cannot unpack outside their folder.
    Texture bake: a failed bake no longer locks its settings, files that could not be saved are reported,
    and pieces that share a mesh name keep the same file names on every bake. The shared armour detail
    texture is handed over between threads safely. A glTF export no longer reads a skeleton map a mesh does
    not have. `legacyanim` reads raw bone indices again (FORK 119's guess had replaced them).

150. **Layers of a level**: the table that says which placed things belong to which layer and tag is read
    (`stingray/level/layers.go`), 60 layer and tag names added. The game itself only spawns the layer
    "Default" and picks the others by their tags. `cmd/tools/levelsurvey` lists the layers, ground numbers,
    planet setups and shaders of all levels of a build, or packs what a level needs into a small game folder.
151. **What each mesh of a unit is for**: a mesh's flags say if it is drawn, only casts a shadow or only hides
    what is behind it, its visibility groups say if it is the intact thing or the wreck, and the distance table
    says which version is the near one (`stingray/unit/mesh_roles.go`). The preview no longer goes by mesh
    names, so shadow and grass-trampling shapes, far versions and wrecks no longer sit inside the model. They can
    still be switched on.
152. **Level options in the preview**: intact or destroyed, biome, enemy, difficulty and single layers
    (`level_view.go`, rules in `stingray/level/layer_rules.go`). Things that stand on the ground are
    lifted to its height and tilted with it, as the file asks. Materials a level swaps are used.
153. **Levels look as on their planet**: ground painted with the planet's own ground textures and colours, its
    rocks and plants in place of the general ones, and its colour grading; a planet picker
    (`extractor/planet_look`, `datalibrary/planet_look.go`, `planet_view.go`).
154. **Prefabs with choices**: a prefab can pick one of several things by weight, hold trees and swap
    materials (`stingray/prefab/choices.go`). The preview rolls again on request and remembers the roll.
155. **Decals**: signs, dirt, blood and road marks are thrown on whatever is inside their box, as in the
    game (`decal_view.go`, `stingray/unit/material/decal_look.go`).
156. **Helpers hidden**: spawn markers, trigger, sound and water boxes, and shapes the game never draws
    (collision, shadow, "keep the ground from being dented") are off unless asked for.
157. **Level and prefab export rewritten** (`extractor/scene`): everything above in one file, with lights and
    their level changes, bodies in the pose the level gave them, each model stored once and placed often,
    and a list of what was missing. Settings: destroyed, enemy, difficulty, no decals, markers, all layers.
    Exported files no longer carry geometry nothing uses. An internal planet name (planet_forest_swamp_base)
    works as planet name too. Units exported without their skeleton no longer lie on their side.
    A level's .blend also gets a sun and a sky ("Daylight", added by the importer): the file holds only its
    own lamps, and everything away from them was black. Each advert screen shows the one picture the game
    picks for its place, not the whole sheet of 16. The block `se_posters_all_01` spawns one of its 13 posters, like its twin.
    The planet region and subregion settings are gone: they picked a random ground, the painted one is known now.
    Levels and prefabs open as .blend too: the importer stopped at the first plain material (lamps, baked ground) and at
    pictures no material shows (Blender 5.3).
    Rocks have their materials in .blend again (since v35 the planet's colour table was written but not found
    again, so they came out plain white). Rocks made for the ice planets are only snowed on there (`material.SnowOnRocks`, our reading
    of the files). The shape that keeps the ground from being dented is no longer exported as a white plate.
158. **Painted ground baked into pictures**: colour, normal and roughness, 40 pixels a metre, so any
    program shows the ground.
159. **Plain pictures for .glb and .gltf** (`extractor/plainlook`, `extractor/material/lut_bake.go`): rocks,
    houses, wall kits, rubble, weapons, vehicles and armour mix their look from masks and tables, and came
    out white, grey or as mirror-like metal in other programs. They now get ordinary colour, normal, roughness
    and metal pictures with edge wear, painted patterns, snow and moss. Colour tables were read as linear and
    came out too pale. Lamps and fences get their one colour. The game's vertex colours are masks: they are
    kept as `_MASKS`, so that programs do not dye the model with them. The .blend route is unchanged, it has
    node groups for all this. Level files drop the masks and tables and keep their names.
    Only real metal is metal now: rocks and plants had their wetness and light-through-the-leaf values read as metal
    (in .blend too), and materials without a metal picture (posters, lamps, screens) took glTF's
    default, which is fully metallic. Rock pictures are turned into linear colour before mixing, they came out too pale.
    A .glb of a model checked the format chosen for materials, not for models, so cars and armour stayed white
    unless both were set. Posters have their torn edges and screens glow (`flat_things.go`, .blend too).
    With "all textures" on, a kind of picture the exporter does not use is reported once, and only if it matters.
160. **Shader reading follows the file**: the reader for a base material's own shaders guessed where lists
    end and stopped with "not a DXBC file" on newer builds. It now follows the counts in the file, knows
    both pass sizes and that newer builds store a repeated shader once (`stingray/unit/material/gpu.go`).
    All 542 base shaders and 912 shader libraries of the 2026-12-10 build read to the last byte (they
    were read with a second, independent reader before). The shader export writes each shader once, named by variant, layer and
    stage, plus `shaders.txt` with the whole structure. Live shaders carry no names: textures, values
    and samplers get theirs from the tables beside the code. `glsl` stays text for reading, not for running;
    compute shaders are written too. The `decal_id` "unused" mark of the exporter works on live builds again.
    The August 2023, February 2024 and January 2025 builds read whole too (samples of 90 to 110 base
    shaders and every library each).
161. **Blending, sides and cut-outs from the shader's own render states** (`stingray/unit/material/look.go`):
    the preview's glass pass and the glTF export guessed from names and texture alpha. They now read
    how the game draws the base shader: blend mode, back faces, depth writing, cut out pixels, glow.
    Names only decide when the shader file is missing, and for holograms. Scopes are solid again, one-sided
    glass is drawn once. The export also takes glass opacity from the settings, and an emissive strength under 1 was
    turned upside down (1/x).
162. **Shader names**: 1,009 thin names (285 list from the pre-release build's renderer files, words of its
    symbol list, guesses checked against the hashes in the live shaders: `gbuffer_opaque`,
    `terrain_masking`, `hdr_transparent_pre`..., and 374 library shaders such as `gui:DIFFUSE_MAP`, which are known
    twice over: the file name is the hash of the same name in lower case) and 29 shader library names. `cmd/tools/shaderinspect`
    prints loose shader files and lists the names still missing.
163. **Materials that were plain white or grey**: one more preview shader (`surface.frag`, chosen by
    `SurfaceRecipeOf`) draws concrete, glass, scope lenses with reticle, eyes, grey pictures coloured by
    a strip, flipbooks, smoke, additive glows, flat colours with worn edges and ship holograms, with the formulas read
    from the game's shaders and written anew. Of 10,405 live materials 2,066 still get the plain
    fallback, 1,879 of them terrain parents that are never drawn. The noise picture of the glow effects (item 114)
    was never bound; it is now.
164. **Ship pieces that drew nothing**: meshes kept in a geometry group (most of the Destroyer) were
    placed on the unit's root instead of their own node, so walls, ceilings and signs lay on their side
    outside the picture. Vistas 40 km wide lay behind the fixed far plane.
165. **Material sets and library shaders**: a material file can hold several named materials, and a
    material can take its shader from a library. Both are read now; the material view shows every material
    of a set, and exporting textures takes them all.
166. **Shader view**: shader_library and shader_library_group files have a viewer (structure, and each
    shader as readable text), and the material view has a "Show Shaders" button that finds the shaders in the
    file, its parent or a library. `gridharness/shadercheck` draws both without the game.
167. **Glowing parts**: material rows that glow (LUT column 13: colour x (1 - roughness) x strength x
    1000, never on cloth) glow in the preview, and Bake writes a `_glow.png` for parts that do. Upstream PR #354
    had the idea of glow in bakes; the code is our own.
168. **City materials and plants**: platform and wall kits without a texture layout (54,829 pieces in the city
    levels) draw as concrete with tile seams, laid on in world space (`surface.frag`, mode kit); base shaders of
    the building family used directly as a material draw like the rest of the family. Plants: leaf normals are
    unpacked the right way, hollows are darker, light shines through leaves. The colours of plants stay as they
    were: treating them as linear values, as the shader text suggests, washes them out. Rocks: the ground-facing blend under moss and snow looked at the wrong axis.
169. **Wet is not metal**: rocks, far background pieces (vista) and screens in the preview and in baked
    pictures read wetness as metal. The game writes "no metal" there and lets wetness raise the specular level.
    Rock colour pictures are turned into linear colour before mixing, as in the exports; rocks were too pale.
170. **Clip decoding follows the engine**: a compressed scale is read like a position
    (`(v-32767)*10/32767`), not as 1 plus a half float; beats are read before the float track names; bone
    numbers go past 0x3FF; a clip is additive when more than half of its bones start at scale 0. The
    Magus's death_suck_1 (pre-release) blew up to 55,000 times its size and now shrinks away as meant.
    Checked on every live clip (11,286) and state machine (470): no errors.
171. **Every part of a state machine is read**: transitions chosen by a value, random starts, event
    markers, ragdoll setups, constraints, IK, springy bones, per bone "what is written" flags. All of it
    is in the readable tree and the JSON export.
172. **The preview and the export use the engine's own curve** between keys, and State simulation plays a
    machine for real: drag its variables, see the blend shares change, send events (also the ones that
    lead somewhere by value), let a clip end. A line says which layer an event moved.
173. **Animation export**: a state's flags say whether position, rotation and scale count; bones keyed in an
    ancestor's space (FORK 123) and clips made for a sibling skeleton (FORK 119) export as they preview.
    3,859 exported clips compared with the game's keys: 0.5 mm off at worst.
174. **Ragdolls**: `.ragdoll_profile` has a readable list (bodies, weights, joint limits), an export (a model
    of the bodies plus a JSON list) and an overlay in the unit preview (Debug info > Display > Ragdoll
    bodies; point at one for its name and weight). Built on FORK 210 and 211 (Havok reader, shapes).
175. **Animation scanner tells folded joints from torn meshes**: torn now also needs streaks longer than a
    fifth of the unit (last ANIM column), and `-why` names the mesh and bones where a clip tears.
176. **Bone weights add up to 1**: they are stored rounded, which tore anything far from the origin: the
    cyborg dropship that flies by 15 km out (12,800 streaks, now 245), the shuttle's takeoff. A node with
    a different scale along Z also got a slightly wrong rest rotation.
    A bone that is turned and stretched unevenly gets its scale from the right side of its matrix.
177. **The window draws on virtual screens**: Xvfb and some remote desktops report 0 Hz and the window
    stayed black.
    Left as they are: destroyer departure alt0 (the clip moves the hull 7 km from its thruster parts, a
    cutscene trick).
178. **Clips made for an older skeleton play right**: 23 cut Helldiver clips (civilian car, cyborg truck,
    hulk and turret, stratagem launcher, three sync deaths, the pathfinder rifle's reload; 13 of them are
    still in the live files) and two of the pre-release Illusionist were made before their skeletons were
    rebuilt with the same bones turned another way, and twisted the body into streaks. The clips carry
    enough of the old skeleton to work out how every bone was turned
    (`stingray/animation/oldrig.go`, table in `oldrig.txt`); preview and export convert them. The driver_turn
    clip, moved over to the new skeleton without its hub bone, is mended too. No other clip is touched.
179. **Animation export that Blender plays right**: Blender's glTF importer drops the slopes of cubic curves
    (seen in 5.3.1), so the curves of FORK 172 moved unevenly there: a Charger's walk was up to 25 cm off.
    Clips are now written as the game's own keys plus extra keys where the curve bends, at most about
    0.2 mm off, for about the same file size. The cubic curves are still there as a setting
    (Unit > Cubic animations) for programs that read them fully.
180. **Helldivers 2 particle effects can be read**: every `.particles` file of the live game (3,061) and of
    the August 2023 build (1,870), byte for byte, with all their instructions, and a player that runs them:
    where particles start, how they move, turn, grow and fade, trails, particles that emit others, beams,
    lights, and the values and triggers the game sets. Package `stingray/particles`, which still reads
    Helldivers 1's.
181. **Helldivers 2 effects play in the preview**: smoke, explosions, fire, liquids, sparks, tracers, arcs,
    beams, shields, thrusters, decals, debris models and the lights they throw on the ground, with
    exposure, glow, wind, the parts one by one, and buttons for what the game triggers (`effect_look.go`
    picks a look from the material's base shader and settings, `effect_render.go` draws). An imitation of
    the game's shaders, not a copy: colours and motion come from the files, the light is a guess. A part
    that can't be drawn says why. `cmd/filediver-gui/gridharness/effects` draws effects to pictures.

182. **"Used in" and Inspect for Helldivers 2 effects**: a material, model or effect lists the effects that
    use it ("model in effect", "simpler version of"); the index is rebuilt once. Inspect sums an effect up:
    how long it lasts, how far it shows, and for every system its number of particles, material, model,
    light, colours over life and operations in words (`stingray/inspect/hd2_particles.go`).
183. **Effects can be changed and saved as an asset mod**: under the effect preview, "Change it" sets one
    colour, hue, saturation, brightness, size, opacity and amount for all or some parts, with the result
    playing at once. "Save as mod" writes a normal patch zip into the export folder. The effect keeps its
    size, only numbers change (`stingray/particles/edit.go`). Where the colour is in the material or its
    ramp texture, those are copied under new names, so other effects keep theirs
    (`extractor/effectmod`, `stingray/patch`). Not tried in the game yet. Coloured pictures are only
    tinted, and only the current version's effects (0x73) can be changed.
184. **Effect models in their real colours**: thrusters, chips, shells, leaves and the like are grey as units
    because their material is in the effect. The unit preview gets "As in the effect", with a list of
    the effects that use the model; it shows the model still and close up, or moving
    (`effect_models.go`). The list of all effects is read in the background the first time it's needed.

185. **Fewer empty effects, fuller explosions**: timed emission reads its times as seconds and its last number
    as the upper limit of the velocity kept (it was taken for a chance), so parts that never came now do.
    Particles that live less than a frame still emit. The preview skips an empty start, retries what only
    shows by chance, lets trails fly ("Flying"), and says so when every part of an effect is switched off.
190. **Interface skins** (Settings > Preferences > Interface skin; stats viewer: View menu): besides Filediver's
    own look, which stays the default and is unchanged, there are Field Console (dark olive, signal orange) and
    Night Watch (blue-black, sea green). Both are original designs drawn from numbers in
    `imgui_wrapper/skin.go`; they hold no pictures or fonts. The accent colour can be changed and the corner
    marks turned off.
191. **Own interface font**: any TTF/OTF on the user's disk can be used for the interface text. Only its path is
    saved. The file is checked first (ImGui stops the program on a font it cannot read); a bad or missing
    file falls back to the built-in font, which also fills in characters the font lacks.
192. **Item cards in Game Stats** (also hd2stats): an item's page starts with its icon, model number, name,
    tags and description, and the item list has small icons. Icons come from the game folder that is
    open (package `cmd/internal/itemart`: the item's icon material, else the texture of that name); texts
    from its language file, else from the bundled history. The game's icons are masks without colours:
    red is drawn in the kind's colour (attacks red, support blue, defence green, mission yellow, chosen by
    the icon's file name), green and white pale. Without a game folder there is only the text. Items whose
    history name is a code name (`energy_revolver`) show the game's name when it is known. Filediver
    ships no icons.
193. **Model Grid: Weapons** tab: primaries, secondaries, support weapons and throwables, each drawn whole
    (default optics, muzzle, magazine and underbarrel on their attach nodes) from the side, muzzle to the
    right, under its in-game name. The list and default attachments are the live game's, from the bundled
    history and entity tables; a weapon whose model the opened build lacks is left out. Clicking a tile
    shows the weapon in the Preview from the same side.
194. **Sights on the rail**: in assembled weapons (Weapons tab and Preview) a sight stands on the weapon's
    rail. A sight model's origin is in the middle of its lens; its own node `attach_offset` marks the foot,
    and that node is what goes on the weapon's `attach_optic` (or `attach_optics`). Before, the lens sat on
    the rail node, so sights were 3 to 14 cm too low. Same rule as in the maintainer's Blender add-on.
200. **Faster file search**: the Browser's list is made from an index held in memory, so typing in the search
    box no longer rebuilds everything for each letter. With 300,000 files a search takes about 10 ms instead of
    300, an empty search box 2 ms instead of a second. The results and their order are the same. Search by
    metadata skips files without the fields first.
201. **Smaller caches of archived builds**: the caches of FORK 118 are compressed, split in file lists and search
    data, and capped by size instead of number (300 MB, least recently used goes first; Preferences changes
    it or turns them off). The versions slider uses the same ones. Nothing is written when the drive has less
    than 2 GB left, and saved Used in indexes are capped at 200 MB.
202. **All builds** (Tools menu, or the Builds button above a file's metadata): one list of every file of every
    archived build, with the first and last build that has it. Search it by name or hash, filter by type, or
    show only files that are not in the Browser's build, are gone from or new in the newest build, went
    missing and came back, changed size, or are in one build only. A bar shows the builds that hold the
    selected file; click one to preview the file from it. It works with the normal game folder open too, using
    the archive opened last. The index is made once and later only new builds are read. On the command line:
    `filediver -g ARCHIVE --find-builds PATTERN` (`-T` limits the types), tab separated.
    `archive-check -index` and `-caches` time and check both against a real archive.
203. **Caches on disk** (Preferences): the size of each kind of cache with a Clear button.
204. **Builds open faster**: the file tables of a build's archives are read several at a time, and of the slim
    edition (all builds since December 2025) only the start of each archive is unpacked instead of the
    whole first part. This counts for the game folder as well.
210. **Havok reader** (`stingray/havok`): reads any Havok tagfile (2019.1) by the type list it carries, so
    every field has its name. Written from the files themselves; no Havok code is used.
211. **Collision shapes** (type `physics`): exported as a model (`.physics.glb`, one node per body on its
    joint, coloured by collision filter) and a list (`.physics.json`: bodies, mass, shapes, surface materials,
    filters). Setting: Physics. Also fixed: the command line's `-T a,b` found nothing, because a file had
    to have every type in the list.
212. **Fonts and texture atlases**: a font becomes a readable picture (distance fields are turned into
    letters), a BMFont table (`.fnt`) and a list (`.json`), with a switch for one picture per character. A
    texture atlas becomes one picture per icon and a list. Setting: Font.
213. **Camera shakes in plain words** (`.camera_shake.txt`) and as `.json` with every value.
214. **Table files** (`stingray/tables`) as `.tsv`: system error texts, sound event names and ids, animation
    event names, language packages, which package holds which asset, level tags (`geleta`, over 200,000
    tagged objects), custom sound event settings, network types, objects and calls, surface materials and
    motion presets, vector fields and renderables (these two also raw: they are only partly understood).
    A layout that does not match to the last byte comes out raw with a report, never as guesses.
215. **Havok data as JSON**: ragdolls, IK skeletons, cloth, surface properties, navigation settings, one file per
    tagfile inside. Settings for 213 to 215: Data.
216. **Collision in the preview**: a `.physics` file opens in 3D on its unit's model, with a switch per collision
    filter and one for the model. Any unit can show it too: `{}` button, Collision shapes. It follows
    animations. Own files `unit_collision.go`, small hooks in `unit_preview.go`.
217. **Views for the types above** (`data_views.go`): type with a game font, browse an atlas by picture, see a camera
    shake as curves and played on a drawn wall, search and sort every table. They are tabs in front of the
    readable tree, which now also reads all these types.
220. **Galaxy map** (Tools > Planets, "Galaxy"; `hd2planets -galaxy`): the war table's galaxy in the planets
    window, with the game's own pictures and settings read from the opened game files. The disc (shape,
    dust, star field, light from the middle, planet shadows), the 55 sectors in their holders' colours and
    the planets' small balls follow the game's shaders (`hologram_galaxy`, `hologram_sectors`,
    `hologram_campaign_unit_standard`), as does the way balls grow slower than the map. Black holes,
    planets destroyed by the death laser, torn planets and rifts use that shader's own effects. Our own
    additions: rings (holder, and Super Earth's share of a fight), names, line colours, free camera.
    `galaxy.go` draws, `galaxyview.go` is the page. Double click opens a planet's globe.
221. **The war day by day**: a time line from 2024-03-02 on with who held which planet, supply lines,
    attacks, defences, planets that moved (Meridia) and what became of others, with a jump to each such
    moment. Bundled facts (`data/war.tsv.gz`, one line of changes a day, 35 KB) from the community's
    public archive github.com/sebsebmc/helldivers-history; `data/fates.tsv` is our own list from the
    game's news. The program itself asks no server for anything.
222. **Planet previews**: planets were drawn as blue or yellow-green balls, because their colours are in
    no texture: the shader works them out from a height map, data maps, noise and a strip of colours.
    `materials/planet_material.go` draws all three kinds, the hologram planets (with their glow; their
    planet mesh has no known name, so only the glow was picked), the planets seen from the ship and
    the galaxy map's balls. The recipes (`shaders/planet_surface.glsl`, `planet_ball.glsl`) are
    shared with the Planets window. Seen from the ship is the hologram's recipe without lines, with
    lights at night only (a guess) and no clouds.
223. **Save pictures of planets and the galaxy**: the view, a whole flat map with a transparent background,
    or the ground for wrapping around a ball, up to 16384 pixels wide, with names if wanted. Drawn in
    tiles (`export.go`). `hd2planets -export FILE -width N`.
224. **Planet as a ball for Blender**: a `.glb` with colours, bumps and lights as pictures. Checked in
    Blender 5.3. `hd2planets -export FILE.glb`.
225. **The globe as the ship shows it**, matched to in-game screenshots: on the holotable it is nearly as wide
    as the table and sunk into its bowl (it was a small ball floating above); milky surface, bright rim, fine
    grid, a ring in the holder's colour, yellow light on planets in the gloom. "Haze" 0 gives the bare
    planet. Region borders are off at first, the game does not show them. The coast of the polar seas is new:
    most planets have no sea map in the files, so it is made from their polar regions with a made-up ragged edge.
226. **Gloom on the galaxy map**: the game's own two pictures and formula (`shaders/gloom.frag`), thickness per
    planet spread over the area nearest to it.
227. **Your destroyer and the Democracy Space Station** as small models on the galaxy map, from the game files.
228. **Flags of special forces** beside planets, with the game's banner and icons. Stronger sector colours,
    names of the sides along the rim, names in the holder's colour with a fight bar, glowing supply lines.
    What 226 to 228 show about the war is a snapshot of one day (`data/snapshot.tsv`, 2026-12-29, facts from
    the community's war API, names from github.com/helldivers-2/json, MIT) and is labelled with its date.
    Which flag the game picks when a planet has several is not known; SEAF comes first here.
229. **Cities and megafactories on the globe**: glass blocks over their regions (red for factories, blue for
    cities), the game's icon, name and health bar lying on the ground. The files hold no model of the
    blocks, so which block stands where is made up. City spots compared with the game on Gatria and Charon
    Prime: both right. Charon Prime's factory Maskin is new in the list.
230. **Game Stats, more field names**: 170 settings that were numbers now have names, found by comparing the
    order, sizes and name lengths of the stripped layout with the last one that had names (moved blocks, wider
    flag words, changed offsets), plus 12 type names. `dltables/runs.go`, `dltables/data/extra-names.tsv`.
231. **2,599 more asset names**: network messages, menu texts and files, item ids, asset paths and
    animation events, each checked against its hash.
232. **Values by name from the menu files**: stratagem types, armour passives, boosters and currencies show the
    game's own names instead of numbers (`dltables/menuenums.go`, `data/menu-enums.tsv`).
233. **Model Grid: tabs for cut units and a "Has decals" filter**: cut units are sorted into the same tabs as
    the rest (levels, buildings, animated and so on). The filter keeps units with a decal sheet in one of
    their materials or put on by an armour or cape kit.
234. **Kit Assembler: mounted parts play along**: a turret or weapon on an assembled vehicle plays the clip
    that belongs to its parent's clip, in step (Animations window, "Mounted parts play along"). Clips belong
    together when they are the same file, share animation events, or have the same name; many vehicles have none.
235. **Name guesser: sound names checked twice**: the game keeps a second hash of its sound names. A guess that
    fits both is marked as certain, and names only that list knows can be guessed too.
236. **Game Stats history rebuilt** with the new names (105 builds). A named stat that goes away and comes back in
    a later build keeps both periods; the later one used to be lost (`tertiary_fire_mode` on 139 items).
237. **hd2stats as a package** (`cmd/hd2stats/statsapp`), so a repository of its own can build it; its own icon
    and version details on Windows.
238. **Sound banks: what plays a sound**: under each sound the preview lists the game's events that play it, how
    far they can be heard, how long they last and whether they loop (package `soundinfo`, from the build's
    `wwise_metadata`). Single `.wwise_stream` files do not have it: the link is in the bank. The
    `.wwise_metadata.tsv` export had the longest and shortest duration swapped; its columns are named now.
250. **Helldivers 1 materials that move and mix**: ground lays its up to three extra materials where the
    vertex colours say (the snow, sand and road tiles used to show one plain texture), textures slide,
    turn and flick through pictures, lights and glows pulse, plants sway, water has waves, menu pictures
    their scan lines, and vertex colours tint. What a shader does with them is read from the game's compiled shaders
    (`stingray/hd1/generate/shaders`, extra columns of `shaders.txt`). The game's formulas are in
    `hd1.frag`, `hd1_ground.frag` and `object.vert`.
251. **Levels in the preview, whole**: a **Map** button in the preview's toolbar picks the variation of a
    level (time of day and what stands there), or shows all of them at once. A Helldivers 1 level holds
    several sets of objects, of which the game takes one per mission; its scattered plants, areas, trigger
    boxes, routes and sounds are read too, and can be drawn over the map. Helper boxes that the game
    doesn't draw are hidden. Copies of a unit with their own materials now show them, in Helldivers 2
    levels too. `stingray/level/extra.go`, `stingray/hd1/level.go`, `previews/level_variations.go`.
    Not read: level flow and the navigation mesh.
252. **Helldivers 1 levels and materials in Blender**: an exported level has a collection per variation
    (only the first one of each kind shown), one for what the game doesn't draw, and outlines for its
    areas, routes and sounds; the same is in the `.json`. Mixed ground, snow on top of things, water,
    shields and things that move or pulse get a node material (`hd1_material_loader.py`), driven by the
    frame. Vertex colours are only exported as colours where the game multiplies with them; masks are in
    the attribute `_HD1_COLOR`. For both games, copies in a level whose unit has several meshes get the
    right material on each (`mesh_materials`). The importer also runs on Blender 5.3 now.
253. **Helldivers 1 divers climb in and out**: with an enter or exit clip the diver moves between the
    vehicle's door and the seat, as the game's scripts do it (in the preview, and in the export as
    channels of a node between seat and diver). `extractor/vehicle_scene/slide.go`.
254. **Helldivers 1 ground decals**: the dirt, scorch marks and shadows that the first game lays on the
    ground from boxes (about 3,000 in its levels) are drawn in the preview (`previews/hd1_projectors.go`,
    `hd1_projector.frag`), and exported levels get them in Blender as thin pieces of ground that follow
    what is below. Burn marks and destroyed versions of a unit are in the export too, but hidden. For
    both games, parts that start out hidden now stay hidden on every copy of a unit in a level.
255. **Helldivers 1 next to the new readers**: converted files carry what the newer code asks for
    (the kind of a material, the longer state machine header, what a state writes, the flags of a
    mesh), the markers of its animation states are listed, and the exporter's rules for Helldivers 2
    parts and baked materials leave the first game alone. For both games, a bone that is turned and
    stretched unevenly gets its scale from the right side of its matrix.
260. **Sample Mission window** (`extractor/mission`, `extractor/scene/mission.go`, `app/sample_mission.go`,
    `cmd/filediver-gui/sample_mission_window.go`; CLI `--sample-mission SEED[:SIZE]`): makes a map the way
    the game does, from its own recipe and building blocks, to look at or export as one model. The files
    hold which zones a planet has, how their ground is shaped and painted (the generator shaders' formulas
    and noise picture), and which blocks stand on it how densely; that is followed. The shapes of the zones,
    the paths, where places of interest go and the order of things are not in the files and are guesses,
    marked "guess" in the code. The map of a mission somebody played cannot be made: it comes from the server.
    Not in it: water surfaces, fog, objectives, enemies, cities. `levelsurvey -missions all -pictures dir`
    makes one map for every kind of planet; `gridharness -mission planet:seed:size` draws one.
261. **Our own Blender exporter in the release**: ScriptsDist is built from this repository and downloaded from
    the fork's release (`scripts_dist.go`); upstream's v0.7.74 stops at levels, lamps and baked ground. A copy
    that is out of date is pointed out at the start, one that was never installed is not.
262. **33,689 more names** (name guessing of 29 and 30 December 2026): 2,609 file and shader names, 12,448 sound
    events, and 18,632 text keys and ids. Every name matches its hash, the sounds match their second id too, and
    none shares a hash with a name that was there before. The backwards solving of letters follows an idea of
    Payton Rogers (paytonrog, stingray-murmurhash64a-cracker), who also found 69 of the sounds, and swapping
    words in known sound names follows bnnm's wwiser-utils; the code used is our own. `addnames` now reads names
    with spaces when their hash is on the line.
263. **Vertex colours are masks, not paint**: exports of Helldivers 2 models multiplied the pictures with the
    mesh's vertex colours. The game keeps masks there, often all zero: balcony plants came out black and two
    kinds of flag invisible. They are now called `_MASKS` in every format; the Blender importer names them
    `Color` again for the snow material.
264. **Damaged files no longer eat the memory**: the readers of units, geometry groups, bones, levels, prefabs, plants,
    state machines, animations, entities, materials, shading environments, packages, texts and archives believed
    every number in a file. One broken number could ask for tens of gigabytes and end Filediver. A list that would
    be longer than the file itself is now refused with a message (package `stingray/damaged`), and a broken file
    gives an error where it crashed. 40,000 randomly damaged files: no crash, 19 MB at most (before: out of memory).
265. **Cloths as .obj**: exporting a `.cloth` also writes `.cloth.obj` with every simulated cloth in it (near, far, with a
    backpack), to be opened in Blender. Points that hang on the body are red (vertex colours).
266. **Armour tiles with capes**: the Model Grid's Armour tab has "With capes" and "From behind". The cape has the
    colours picked in the Kit Assembler, or the set's own.
267. **Who plays a sound file**: a single `wwise_stream` now shows, as banks do (238), which events play it, how far it is heard
    and how long it lasts, and the sound banks they are in. The first one you open reads all sound banks of the build in
    the background, which takes a few seconds or more. In the build of 2026-12-10, 16,114 of 17,008 sound files have an answer.
268. **Paths and triggers in levels**: the splines (curves things move along; 270 levels have some) and trigger boxes
    (one level has one) of Helldivers 2 levels are read. "Show paths and triggers" in the Level view window draws them; .json
    exports list them, and models carry them for the Blender importer, which puts them in hidden collections.
269. **Coloured houses in .glb levels**: the game picks a house's colours by where it stands (east + north, all sets of its
    colour table once every 150 metres). Exports with plain pictures always took the first set, so all houses were
    grey. Now they match the preview and .blend. A house that stands in several places is in the file once per colour set.
270. **Clear coat, rainbow sheen and fuzz on armour in the Preview** (`lut.frag`, `lighting.frag`): helmet
    visors get the glossy layer the armour table describes (amount, roughness and fine bumps of their own;
    those bumps were mixed into the paint before), painted plates the thin blue-white sheen seen in the
    game, cloth its fuzz at the edges. The specular level of the table is used. Also put right: the fine
    bumps went in mirrored, and the woven kind of surface read an empty picture (`composite_array` was
    bound as the wrong type of texture), so it had no weave. The recipe is checked against the game's
    shader; how the lights look in the coat (soft round panels) is our choice. Baked textures keep the
    paint only, a texture has no viewing angle.
271. **Skin of the ship's crew in the Preview** (`head_material.go`, `head.frag`): the plain fallback took the
    roughness in the picture's alpha for see-through and cut holes into the faces. Skin now has its
    own roughness range and lets light spread below the surface, red the furthest, so shadow edges are
    soft and warm; the bare skin on armour (138) does the same. How far it spreads is read from the
    material's under-skin colours, the look itself is our approximation of the game's two highlights.
272. **Eyes in the Preview** (`eye.frag`): iris colour from the game's table of irises, white and wet shine.
273. **Skin and eyes in exports** (`extractor/material/heads.go`, `skin_material_loader.py`): crew heads came out
    speckled black, bare skin on armour black (.glb) and all eyes white. They now carry pictures any glTF
    program understands: colour, a proper normal picture, roughness, and the iris in its colour. The Blender
    importer's skin shader was never chosen for heads (it asked for exactly two textures and nothing
    else); it is now, with the roughness range and a little light below the skin. Armour skin in a
    .glb has the first of the skin tones.
275. **Clouds and haze on the planets seen from the ship** (`planet_space.glsl`): the planet models get the
    game's cloud layer with its shadow, haze in the low places and lights that hide under the clouds, after
    the game's shader. Air, clouds and rim take the colour of the planet's own air from the sky settings
    (`extractor/planet_look/sky.go`): magma's is grey red, the desert moon's grey. The planet models also
    looked grainy because the size of a pixel was reckoned for a ball of size 1; that is right now. Not in it:
    drifting clouds, light and shadow of other planets.
276. **Moons and asteroids** (`space_object_material.go`, `space_object.frag`): the moons, small planets and
    asteroids of the skies are coloured the way their shader does it: two kinds of ground, a strip of
    colours, craters, and lava that glows by its temperature. They used to show a data map.
277. **Gas giants**: their bands and storms, from the game's flow maps and colour table. The wind stands still.
278. **Rings, suns and the light around suns**, see-through where they are in the game. The two flat pictures of
    a sun's glare are drawn as the shaders have them, without the game's bloom.
279. **Planet skies and space behind the preview** (`planet_sky.go`, `planet_sky.frag`): the sky list has the sky
    by day, at sunset and by night of the planet a level is shown on or that the extractor config names, or else
    Super Earth's, and space. The air's settings are the game's, the scattering is the textbook way, so
    colours are close rather than exact. Sun height, brightness and the stars are our choice (the game's
    picture of space holds only its mist), and clouds are left out. For tests: `HARNESS_SKY` and
    `HARNESS_PITCH` of gridharness, and `shaderinspect -glsl -vertex` for vertex shaders.
280. **Skins and entities in the Preview** (`unit_skins.go`, `datalibrary/unit_entities.go`; the idea and the
    tables are upstream's, ryanjsims, pull requests #349 and #354): a weapon or vehicle shown on its own has a
    Skins menu with its paints and the other materials the game gives it, and, when several things in the
    game use the model, an Entity choice in the settings. An export takes the entity you pick. Differs from
    upstream: read once and only when a unit is on its own, skins an older build does not have are left out,
    hidden parts of the entity before are forgotten, going back to the first material works, and the table of
    who uses a unit follows the opened build. It also finds the entities that were listed by hand before.
    For tests: `HARNESS_SKIN=<number>` of gridharness.
281. **Upstream master 9d767e4 merged** (pull requests #349 to #354, BSD-3-Clause): Blender materials for moons and
    gas giants, planets, rings and asteroid belts exported on their own models, two more glowing materials. Its
    bakes leave out faces with negative UVs, which painted over the right ones; here they only fill what nothing
    else paints, or some armour pieces would have holes. Kept ours: the lighting, the
    glow picture of bakes, the packed and planet materials in the Preview, emission strength in glTF (upstream turns
    values below 1 upside down). A build without the planet model gets the flat square, as before.
282. **Game tables read with the right entry size** (upstream bug): ten component structs were a few bytes
    shorter than the game's type library says, and they are read as one array, so every entry after the
    first was read shifted. Visible in the Kit Assembler: the oil rig's extra tank sat 3 m too high. Five
    more (avatar, beam weapon, explosive, projectile weapon, weapon data) and the interact zones have
    changed inside and still do not fit; nothing in Filediver shows them.
283. **Audit of the merged branches** (2026-12-31): an entity picked in the Preview (280) counts for exports of that
    model only; it was written into the export settings, so every other model got its skins too and the choice was
    saved. Colours over 1 of suns and rings go into the strength, as glTF wants. One setting that does not fit in a
    damaged file no longer costs the whole material, and a house without a valid place no longer stops a level export.
    Weapon paints without a name in the opened build got one shared material; each has its own again.
284. **344 more names** (name guessing of 31 December 2026): 211 file paths and 133 sound events. Every name matches
    its hash; the sounds match their second id too.
285. **Cities in Sample Mission** (`extractor/mission/city.go`, `city_plans.txt`): new "Map type" (countryside, Super
    Earth city, Automaton megafactory) and "City plan"; on the command line `--sample-mission SEED:SIZE:city` or
    `:megafactory`, and `:PLAN` after it. The game does not invent its cities: it picks one of 15 plans drawn by hand
    (block middles, street widths, a map of districts) and fills the blocks by chance. The plans are carried in a text
    file of our own, made from the 8.0.0 settings, because the table they are in is not part of `datalibrary`. How the
    blocks are filled follows the game's steps where they are known; what is a guess says so in the code. Size 768 m is
    new. Same map numbers still give the same countryside maps. Also fixes `datalibrary/region_settings.go`: only the
    first of a region's recipes was read right, now all are, with the districts and district maps of its cities.
286. **Colonies in Sample Mission** (`extractor/mission/colony.go`): one more "Map type", on the command line
    `--sample-mission SEED:SIZE:colony`: a countryside map with walled Super Earth towns. A colony has no plan. Its zone
    (one more each for bugs and Automatons) was in `datalibrary` already: walls, gates, houses and road markings on a
    grid of 32 m, with their order, chances and which part of the edge each wall is for. How a block lies on the
    grid is read from the blocks, the steps that shape a town follow the game's. Guesses, marked in the code:
    how many towns and how large, which places of interest they have (those with "colony" in their name; farms and other
    "satellites" go outside), where each road marking goes, and the land round a town. Same map numbers still give the
    same countryside and city maps.
287. **Files for 3D printers** (`printstl`, `cmd/norftech-stl`): new model format "stl" with a print size in
    millimetres (`--model-format stl --model-print-size 150`). An .stl holds flat triangles only, so the smooth shading
    and the normal maps of a game model used to get lost, and its open, overlapping shells confused print programs.
    `printstl` makes one closed skin around the model, turns the drawn normals into real shape, makes thin walls
    0.8 mm thick and stands the result upright. A file has 125 to 250 MB. It knows nothing about the game: it takes any glTF document, or loose
    triangles (`printstl.Close`). `norftech-stl` is the same as a small program for .glb files; the Blender add-on
    in `scripts/norftech_stl` calls it. The .stl has no colours, bones, animations or other levels of detail, and
    exports with "single file" on still write one .stl per model.
288. **Audit 2026-12-31**: a "%" in a text that is not ours (a mod's description, a folder's name, a passive's
    text) was read as a printf command by Dear ImGui, which could print rubbish or end the program; such texts now go
    through `imutils` (`plain_text.go`), use those calls for every text that is not written out in the code. A mod whose
    folder has a name that Windows can't keep ("Vol. J.R.") lost its files. An .stl is written beside the old one
    and takes its place when it is whole; `norftech-stl` never writes over the model itself. brotli, compress and
    x/text raised past known faults (GO-2026-6888, 6865, 5970).
289. **The cache is kept** (`app/cache.go`, upstream bug): where the local time is UTC, as in Britain and Portugal in
    winter, the saved list of game files never counted as valid, so every start read the whole game again. Putting a
    mod into the game or taking one out no longer makes the list old either; mods are not read from there.
290. **Open a mod** (Tools > Open a mod; or drop the mod on the window or on the program; `--mod` and
    `--mod-options` in the command line version): a mod (.zip, .7z, .rar, an unpacked folder or one patch file)
    is laid over the game's files with the options you tick, the way the game would load it. Its models,
    textures and sounds take the place of the game's own in the Browser, Preview, Model Grid and export; one box
    lists only the mod's files, one button takes it off again. The mod and the game are only read, and nothing of
    the mod gets into the saved file lists of a build. The Used in window keeps an index of its own for each mod.
    The Patch Exporter add-on still works on the game's files. Models without a triangle, which is how
    many mods take a piece away, no longer crash the export and the Preview. Package `modkit` is the reading half of
    the package that the Norftech tools use to change mods and save them again.
291. **Faster exports** (`dds/decompress.go`): the most used kind of game picture (BC7) is read on all processor cores
    instead of one, with the same pixels.

## Adding newly found names
`cmd/tools/addnames` reads name guesser result files and adds the names Filediver does not know yet:
64-bit names to `hashes/cracked.txt` and `hashes/hashes.txt`, thin (32-bit) names to the last section
of `hashes/thinhashes.txt`. Run it from the repository root:

```
go run ./cmd/tools/addnames -n path/to/found.txt      # dry run: what would be added
go run ./cmd/tools/addnames path/to/found.txt path/to/found-names.txt
```

Tab separated files with a hash column (`found.txt`, the TSVs in the guesser's `results` folder) are
checked: a name is only taken if its hash matches the one on its line. Plain lists (one name per line,
like `found-names.txt`) cannot be checked, so only feed it lists of real hits; `-thin` reads such a list
as thin names. `-require file` reads only the lines of a `found.txt` whose kind is `file` (the safe
hits; check `other` hits by eye first). Running it twice adds nothing twice. Then commit `hashes/`.

The names were found with the name guesser of IveConqueredAllTheChippy (GitHub).

## Environment variables
| variable | meaning |
|---|---|
| FILEDIVER_GAMEDIR | game folder override |
| FILEDIVER_HD2_KEYFILE | path of a key file for builds that seal their tables: a small `.hd2key` text file of your own (format in package `tablekey`); read at run time, never stored. Filediver ships no key. Also used by the Game Stats window for builds newer than its bundled stats |
| FILEDIVER_RENDER_KITS | output folder; starts the GUI in batch mode, renders every kit to `<kit id>.png` plus `manifest.json`, then exits (resumable) |
| FILEDIVER_RENDER_ONLY | comma list of kit ids (default: all) |
| FILEDIVER_RENDER_SIZE | width in px, default 384 |
| FILEDIVER_RENDER_DEBUG | per-kit log |

This fork reads game files offline only. It does not touch the running game, online services or anti-cheat.
