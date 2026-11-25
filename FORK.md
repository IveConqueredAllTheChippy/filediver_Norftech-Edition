# About this fork

This is a fork of [xypwn/filediver](https://github.com/xypwn/filediver), based on upstream v0.7.64
(commit `21ae4cb`). All credit for Filediver itself goes to its authors and the people listed in
[README.md](README.md). The BSD licence in [LICENSE](LICENSE) applies to this fork unchanged.

## What the fork adds (one commit each, in order)
1. **release-build-compat**: small fixes so release builds of the game load.
2. **hd2launch**: launch helpers, model grid and unit preview changes.
3. **vehanims**: vehicle animation viewer; exports a vehicle with a diver dummy per seat to glTF.
4. **armorset**: armor set browser with passive bonuses.
5. **kitbatch**: batch renderer for customization kits (see below) and kit thumbnails.
6. **icons**: `cmd/tools/hd2icons`, a small CLI that exports icons.

## Environment variables
| variable | meaning |
|---|---|
| FILEDIVER_GAMEDIR | game folder override |
| FILEDIVER_HD2_KEYFILE | path of a key file for builds that seal their tables (for example SHODAN's `gamedata.lua`); read at run time, never stored |
| FILEDIVER_RENDER_KITS | output folder; starts the GUI in batch mode, renders every kit to `<kit id>.png` plus `manifest.json`, then exits (resumable) |
| FILEDIVER_RENDER_ONLY | comma list of kit ids (default: all) |
| FILEDIVER_RENDER_SIZE | width in px, default 384 |
| FILEDIVER_RENDER_DEBUG | per-kit log |

This fork reads game files offline only. It does not touch the running game, online services or anti-cheat.
