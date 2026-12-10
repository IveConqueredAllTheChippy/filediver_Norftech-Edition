// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/xypwn/filediver/internal/lebuf"
)

// Havok binary tagfiles (TAG0) are self-describing: each section starts with a
// big-endian word (2 flag bits, 30 bits of size including the 8-byte header)
// and a four-letter tag. Containers hold sections; SDKV holds the SDK version;
// TST1/TSTR hold type names and FST1/FSTR field names.

var havokContainers = map[string]bool{"TAG0": true, "TYPE": true, "INDX": true, "TCM0": true}

var havokTagInfo = map[string]string{
	"SDKV": "SDK version",
	"DATA": "object data",
	"TYPE": "type information",
	"TPTR": "type pointers",
	"TST1": "type names",
	"TSTR": "type names",
	"TNA1": "type list",
	"TNAM": "type list",
	"FST1": "field names",
	"FSTR": "field names",
	"TBDY": "type bodies",
	"TBOD": "type bodies",
	"THSH": "type hashes",
	"TPAD": "padding",
	"INDX": "object index",
	"ITEM": "object items",
	"PTCH": "pointer patches",
}

type havokSection struct {
	off, size int
	tag       string
}

func havokSectionAt(b []byte, off, end int) (havokSection, bool) {
	if off < 0 || off+8 > end || off+8 > len(b) {
		return havokSection{}, false
	}
	v, _ := lebuf.Buf(b).U32BE(off)
	size := int(v & 0x3fffffff)
	tag := string(b[off+4 : off+8])
	if size < 8 || off+size > end || fourCC([]byte(tag)) == "" {
		return havokSection{}, false
	}
	return havokSection{off, size, tag}, true
}

// havokNode reads a tagfile whose size word is at off. Returns nil when there is none.
func havokNode(b []byte, off int) *Node {
	top, ok := havokSectionAt(b, off, len(b))
	if !ok || top.tag != "TAG0" {
		return nil
	}
	n := NO(off, "Havok tagfile", sizeText(top.size))
	var classes []string
	var walk func(parent *Node, s havokSection, depth int)
	walk = func(parent *Node, s havokSection, depth int) {
		label := s.tag
		if info := havokTagInfo[s.tag]; info != "" {
			label += " (" + info + ")"
		}
		c := NO(s.off, label, sizeText(s.size))
		body := b[s.off+8 : s.off+s.size]
		switch {
		case havokContainers[s.tag] && depth < 4:
			for p := s.off + 8; p < s.off+s.size; {
				sub, ok := havokSectionAt(b, p, s.off+s.size)
				if !ok {
					break
				}
				walk(c, sub, depth+1)
				p += sub.size
			}
		case s.tag == "SDKV":
			v := strings.TrimRight(string(body), "\x00")
			c.Value = v
			n.Value += ", SDK " + v
		case s.tag == "TST1" || s.tag == "TSTR" || s.tag == "FST1" || s.tag == "FSTR":
			names := splitZ(body)
			c.Value = fmt.Sprintf("%v names", len(names))
			for i, s := range names {
				if i >= 400 {
					c.Add(N("...", fmt.Sprintf("%v more", len(names)-i)))
					break
				}
				c.Add(N(s, ""))
			}
			if s.tag == "TST1" || s.tag == "TSTR" {
				for _, s := range names {
					if strings.HasPrefix(s, "hk") {
						classes = append(classes, s)
					}
				}
			}
		case s.tag == "ITEM":
			c.Value = fmt.Sprintf("%v objects", len(body)/12)
		}
		parent.Add(c)
	}
	for p := off + 8; p < off+top.size; {
		sub, ok := havokSectionAt(b, p, off+top.size)
		if !ok {
			break
		}
		walk(n, sub, 1)
		p += sub.size
	}
	if len(classes) > 0 {
		n.Children = append([]*Node{N("Havok classes", strings.Join(classes, ", "))}, n.Children...)
	}
	return n
}

func splitZ(b []byte) []string {
	var out []string
	for _, s := range bytes.Split(b, []byte{0}) {
		if len(s) > 0 && isPrintable(s) {
			out = append(out, string(s))
		}
	}
	return out
}

func isPrintable(b []byte) bool {
	for _, c := range b {
		if !isText(c) {
			return false
		}
	}
	return true
}
