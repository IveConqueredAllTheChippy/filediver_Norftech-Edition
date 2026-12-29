package hashes

import (
	_ "embed"
)

//go:embed hashes.txt
var Hashes string

//go:embed material_textures.txt
var MaterialTextures string

//go:embed thinhashes.txt
var ThinHashes string

//go:embed dl_type_names.txt
var DLTypeNames string

// HD1Names are the names of files of the first Helldivers game (fork, FORK.md 125).
//
//go:embed hd1_names.txt
var HD1Names string

// HD1ThinNames are other names in the first game's files: bones, material slots and so on.
//
//go:embed hd1_thinnames.txt
var HD1ThinNames string
