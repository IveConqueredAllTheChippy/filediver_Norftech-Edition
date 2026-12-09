// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"fmt"
	"io"
	"strings"
)

// WriteTree writes a node as indented text.
func WriteTree(w io.Writer, n *Node, depth int) {
	ind := strings.Repeat("  ", depth)
	q := ""
	if n.NameGuessed {
		q = "?"
	}
	switch n.Kind {
	case KindLeaf:
		fmt.Fprintf(w, "%s%s%s = %s\n", ind, n.Name, q, n.Text)
	case KindStruct:
		fmt.Fprintf(w, "%s%s%s {%s}\n", ind, n.Name, q, n.TypeName)
		for _, c := range n.Children {
			WriteTree(w, c, depth+1)
		}
	case KindArray:
		fmt.Fprintf(w, "%s%s%s [%d] %s\n", ind, n.Name, q, len(n.Children), n.Text)
		for _, c := range n.Children {
			WriteTree(w, c, depth+1)
		}
	}
}
