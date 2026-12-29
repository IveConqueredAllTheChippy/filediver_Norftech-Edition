// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import "github.com/xypwn/filediver/stingray"

// SnowOnRocks says whether rocks with the base material rock_snow wear snow on a planet
// (fork, FORK.md 157). override gives the file the planet uses for another. The game's rock
// shaders all come in two versions, snow and the planet's own cover (moss, sand), so a rock
// made for the ice planets is not white on the moor, which gives its own version of that rock
// and of the cover. The files don't say what picks the version; going by the cover is our
// reading of them: only the ice planets use the arctic one. Without a planet it is snow.
func SnowOnRocks(override func(stingray.FileID) stingray.FileID) bool {
	texture := stingray.Sum("texture")
	any := stingray.NewFileID(stingray.Sum("content/art_shared/textures/dummy_weathering_albedo_graded"), texture)
	arctic := stingray.NewFileID(stingray.Sum("content/env_shared_arctic/assets/weathering/arctic_weathering_albedo_graded"), texture)
	cover := override(any)
	return cover == any || cover == arctic
}
