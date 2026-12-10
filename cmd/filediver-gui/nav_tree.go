// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Folder tree for the Browser (fork item 47): the flat file list as an Explorer / regedit
// style tree. Folders come from the known asset paths ("content/fac_helldivers/capes/x"),
// built again whenever the Browser's results change. Files without a known name go into
// one catch-all folder, split by file type. This file holds the model only (no imgui), so
// it can be tested; nav_tree_view.go draws it.

import (
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// unnamedFolderKey is the path key of the catch-all folder. It starts with a byte no
// asset path holds, so it can't clash with a real folder.
const unnamedFolderKey = "\x00unnamed"

const unnamedFolderLabel = "Unnamed files (no name known yet)"

type navNodeKind uint8

const (
	navFolder      navNodeKind = iota // a folder from the asset paths (or the root)
	navUnnamed                        // the catch-all folder for files without a name
	navUnnamedType                    // one file type inside the catch-all folder
)

// navNode is a folder.
type navNode struct {
	kind    navNodeKind
	name    string // last path part, as shown
	path    string // folder path without a trailing slash ("" for the root); key of expanded
	typ     stingray.Hash
	parent  *navNode
	folders []*navNode
	files   []stingray.FileID // in the order of the Browser's results
	count   int               // files in this folder and every folder below it
	byName  map[string]*navNode
}

// navRow is one visible line of the tree.
type navRow struct {
	node   *navNode        // the folder, or the folder holding file
	file   stingray.FileID // zero for a folder row
	depth  int
	folder bool
}

// navNames gives the tree what it needs from the game data.
type navNames struct {
	// name returns a file's known path and whether it is known.
	name func(stingray.Hash) (string, bool)
	// typeName returns a type's name ("unit"), or its hash as text.
	typeName func(stingray.Hash) string
}

type navTree struct {
	root     *navNode
	byPath   map[string]*navNode
	parentOf map[stingray.FileID]*navNode
	files    int

	expanded map[string]bool // kept across rebuilds
	rows     []navRow
	dirty    bool // rows must be flattened again

	// What the tree was built from, to know when to build again.
	builtGen    uint64
	builtNames  int
	builtBuild  any
	everBuilt   bool
	currentPath string // folder picked last (by click or keys), "" for none
	folderFocus bool   // true while the picked folder, not the active file, is the focus
}

func newNavTree() *navTree {
	return &navTree{expanded: map[string]bool{}}
}

// build makes the folders for ids (the Browser's results, sorted by name).
func (t *navTree) build(ids []stingray.FileID, names navNames) {
	t.root = &navNode{kind: navFolder, byName: map[string]*navNode{}}
	t.byPath = map[string]*navNode{"": t.root}
	t.parentOf = make(map[stingray.FileID]*navNode, len(ids))
	t.files = len(ids)
	var unnamed *navNode
	for _, id := range ids {
		var dir *navNode
		if p, ok := names.name(id.Name); ok && p != "" {
			dir = t.root
			parts := strings.Split(p, "/")
			for _, part := range parts[:len(parts)-1] {
				if part == "" {
					continue
				}
				dir = t.child(dir, part, navFolder, stingray.Hash{})
			}
		} else {
			if unnamed == nil {
				unnamed = t.child(t.root, unnamedFolderLabel, navUnnamed, stingray.Hash{})
			}
			dir = t.child(unnamed, names.typeName(id.Type), navUnnamedType, id.Type)
		}
		dir.files = append(dir.files, id)
		t.parentOf[id] = dir
		for n := dir; n != nil; n = n.parent {
			n.count++
		}
	}
	t.sortFolders(t.root)
	t.dirty = true
	if !t.everBuilt {
		t.everBuilt = true
		// First look: open the top folders when there are few (HD2 keeps nearly all
		// in "content"), so the user sees real folders, not one closed box.
		named := 0
		for _, f := range t.root.folders {
			if f.kind == navFolder {
				named++
			}
		}
		if named <= 2 {
			for _, f := range t.root.folders {
				if f.kind == navFolder {
					t.expanded[f.path] = true
				}
			}
		}
	}
}

func (t *navTree) child(dir *navNode, name string, kind navNodeKind, typ stingray.Hash) *navNode {
	if c, ok := dir.byName[name]; ok {
		return c
	}
	var path string
	switch {
	case kind == navUnnamed:
		path = unnamedFolderKey
	case dir.path == "":
		path = name
	default:
		path = dir.path + "/" + name
	}
	c := &navNode{kind: kind, name: name, path: path, typ: typ, parent: dir, byName: map[string]*navNode{}}
	dir.byName[name] = c
	dir.folders = append(dir.folders, c)
	t.byPath[path] = c
	return c
}

// sortFolders sorts folders by name, ignoring case, with the catch-all folder last.
func (t *navTree) sortFolders(n *navNode) {
	slices.SortFunc(n.folders, func(a, b *navNode) int {
		if (a.kind == navUnnamed) != (b.kind == navUnnamed) {
			if a.kind == navUnnamed {
				return 1
			}
			return -1
		}
		if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
	for _, f := range n.folders {
		t.sortFolders(f)
	}
}

// flatten lists the visible rows: every folder in an open folder, then its files.
func (t *navTree) flatten() {
	t.rows = t.rows[:0]
	if t.root == nil {
		t.dirty = false
		return
	}
	var walk func(n *navNode, depth int)
	walk = func(n *navNode, depth int) {
		for _, f := range n.folders {
			t.rows = append(t.rows, navRow{node: f, depth: depth, folder: true})
			if t.expanded[f.path] {
				walk(f, depth+1)
			}
		}
		for _, id := range n.files {
			t.rows = append(t.rows, navRow{node: n, file: id, depth: depth})
		}
	}
	walk(t.root, 0)
	t.dirty = false
}

// visibleRows returns the rows, flattening first when needed.
func (t *navTree) visibleRows() []navRow {
	if t.dirty {
		t.flatten()
	}
	return t.rows
}

func (t *navTree) setExpanded(path string, open bool) {
	if t.expanded[path] == open {
		return
	}
	if open {
		t.expanded[path] = true
	} else {
		delete(t.expanded, path)
	}
	t.dirty = true
}

// setExpandedBelow opens or closes n and every folder below it.
func (t *navTree) setExpandedBelow(n *navNode, open bool) {
	t.setExpanded(n.path, open)
	for _, f := range n.folders {
		t.setExpandedBelow(f, open)
	}
}

// expandAll opens every folder (used when a search leaves few results).
func (t *navTree) expandAll() {
	if t.root != nil {
		for _, f := range t.root.folders {
			t.setExpandedBelow(f, true)
		}
	}
}

// reveal opens every folder above id. It returns false when id is not in the tree.
func (t *navTree) reveal(id stingray.FileID) bool {
	dir, ok := t.parentOf[id]
	if !ok {
		return false
	}
	for n := dir; n != nil && n != t.root; n = n.parent {
		t.setExpanded(n.path, true)
	}
	return true
}

// rowOfFile is the row index of id, or -1 (closed folder or not in the tree).
func (t *navTree) rowOfFile(id stingray.FileID) int {
	for i, r := range t.visibleRows() {
		if !r.folder && r.file == id {
			return i
		}
	}
	return -1
}

// rowOfFolder is the row index of the folder at path, or -1.
func (t *navTree) rowOfFolder(path string) int {
	for i, r := range t.visibleRows() {
		if r.folder && r.node.path == path {
			return i
		}
	}
	return -1
}

// eachFile calls fn for every file in n and below it.
func (n *navNode) eachFile(fn func(stingray.FileID)) {
	for _, id := range n.files {
		fn(id)
	}
	for _, f := range n.folders {
		f.eachFile(fn)
	}
}

// filterText is the text to put in the Browser's search box to show only this folder.
// Empty for the catch-all folder, which has no common name part.
func (n *navNode) filterText() string {
	switch n.kind {
	case navFolder:
		if n.path == "" {
			return ""
		}
		return n.path + "/"
	default:
		return ""
	}
}

// breadcrumb lists the folders from the top down to n (the root not included).
func (n *navNode) breadcrumb() []*navNode {
	var out []*navNode
	for c := n; c != nil && c.parent != nil; c = c.parent {
		out = append(out, c)
	}
	slices.Reverse(out)
	return out
}

// unnamedTypeHint explains a file type in plain words, for the catch-all folder.
var unnamedTypeHint = map[string]string{
	"unit":                        "3D models",
	"texture":                     "images",
	"material":                    "materials (how models are painted)",
	"animation":                   "animations",
	"state_machine":               "animation logic",
	"bones":                       "skeleton bone names",
	"wwise_bank":                  "sound banks",
	"wwise_stream":                "sounds",
	"wwise_dep":                   "sound links",
	"wwise_metadata":              "sound info",
	"bik":                         "videos",
	"bk2":                         "videos",
	"entity":                      "game objects",
	"prefab":                      "prefabs (ready-made object groups)",
	"level":                       "maps and levels",
	"particles":                   "particle effects",
	"physics":                     "physics shapes",
	"geometry_group":              "model parts",
	"speedtree":                   "trees and plants",
	"strings":                     "text translations",
	"font":                        "fonts",
	"ttf":                         "fonts",
	"otf":                         "fonts",
	"lua":                         "scripts",
	"package":                     "packages (lists of files loaded together)",
	"shader_library":              "shaders",
	"render_config":               "render settings",
	"network_config":              "network settings",
	"vector_field":                "wind fields",
	"xaml":                        "menu layouts",
	"ragdoll_profile":             "ragdoll settings",
	"hash_lookup":                 "name lookups",
	"mouse_cursor":                "mouse cursors",
	"wwise_properties":            "sound settings",
	"texture_atlas":               "image atlases",
	"apb":                         "animation blend data",
	"config":                      "settings",
	"timpani_bank":                "sound banks (old)",
	"timpani_master":              "sound master (old)",
	"shading_environment":         "lighting setups",
	"shading_environment_mapping": "lighting setup links",
}
