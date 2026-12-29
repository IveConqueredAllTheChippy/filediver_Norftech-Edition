<div align="center">
# FileDiver Reverse Engineering Tools
</div>

## Setup
- Download and install [Go](https://go.dev/dl/)
- Download this repository as [Zip](https://github.com/xypwn/filediver/archive/refs/heads/master.zip) (or use git clone)
- In the command line, navigate into the repository folder

# Tools

### Hash Tool
Calculate and crack murmur64a hashes.

- `go run ./cmd/tools/hash_tool` for a list of options

### Crossref-checker
Check if selected game files reference any other game files by hash.

- `go run ./cmd/tools/crossref-checker` for a list of options

### Entity Modder
Create patches using modified entity json exports.

1. Export entities to json
2. Find the entity to modify
3. Edit the json file and change some values
4. Run the entity-json-parser tool to write a patch for any number of entity files

#### Entity JSON Parser Options
```
go run ./cmd/tools/entity-json-parser/ --entity-names ... --entities ... [--output <archive-hash>.patch_0] [--levels ...]
```
```
--entity-names 0x1234 0x5678 ...
```
This is a list of entity hashes to be overwritten in the patch

```
--entities ./path/to/modified1.entity.json ./path/to/modified2.entity.json ...
```
This is a list of json files to be parsed and saved as the given `entity-names` in the generated patch

The `entity-names` and `entities` lists must either be the same length, or the `entities` list of files must only include one file. If only a single file is included, every entity in the `entity-names` list will be overwritten with the same file.

```
--output 9ba626afa44a3aa3.patch_0
```
This is the location of the output patch file, which defaults to the boot archive

```
--levels ./path/to/modified1.level.json ./path/to/modified2.level.json
```
This is a list of level json files (which must have embedded entity files) that will have their embedded entity file updated in the patch. This is an advanced, optional feature.

### Add Names
Add checked names from name guesser result files to `hashes/` (64-bit names to `cracked.txt` and
`hashes.txt`, thin names to `thinhashes.txt`). Names with a hash on their line are only added if the hash matches.

- `go run ./cmd/tools/addnames -n <files>` for a dry run, without `-n` to write

## shaderinspect
Prints what is in loose shader files: `<hash>.gpu` (gpu part of a base material) and `<hash>.lib` (gpu part of a shader_library).
- `go run ./cmd/tools/shaderinspect FILE...` prints shader names, contexts, inputs and passes
- `-looks` prints one line per file: blending, sides, depth, glow
- `-glsl gbuffer_opaque FILE` prints the pixel shader of that layer as readable text
- `-unnamed [-try NAMES.txt] FILE...` lists hashed names no list knows, and tries your guesses on them
