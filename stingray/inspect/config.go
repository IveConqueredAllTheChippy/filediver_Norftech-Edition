// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"fmt"
	"strconv"

	"github.com/xypwn/filediver/stingray/config"
)

func init() {
	register("config", "Stingray config (SJSON tree)", decodeConfig)
	register("render_config", "Stingray render config (SJSON tree)", decodeConfig)
}

const maxConfigNodes = 20000

// decodeConfig shows a compiled config as its tree (FORK.md 102).
func decodeConfig(main []byte, lk Lookup) ([]*Node, error) {
	v, err := config.Decode(main)
	if err != nil {
		return nil, err
	}
	count := 0
	var conv func(label string, v any) *Node
	conv = func(label string, v any) *Node {
		count++
		if count > maxConfigNodes {
			return nil
		}
		switch v := v.(type) {
		case config.Object:
			n := N(label, fmt.Sprintf("{%v}", len(v)))
			for _, m := range v {
				if c := conv(m.Key, m.Value); c != nil {
					n.Add(c)
				}
			}
			return n
		case []any:
			n := N(label, fmt.Sprintf("[%v]", len(v)))
			for i, e := range v {
				if c := conv(strconv.Itoa(i), e); c != nil {
					n.Add(c)
				}
			}
			return n
		case float32:
			return N(label, FormatFloat(v))
		case string:
			return N(label, strconv.Quote(v))
		case nil:
			return N(label, "nil")
		default:
			return N(label, fmt.Sprint(v))
		}
	}
	root := conv("config", v)
	if count > maxConfigNodes {
		root.Note = fmt.Sprintf("only the first %v values are shown; export as JSON for all", maxConfigNodes)
	}
	return []*Node{root}, nil
}
