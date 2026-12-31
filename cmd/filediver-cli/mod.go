// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/modkit"
	"github.com/xypwn/filediver/stingray"
)

// layMod lays a mod over the game's files (--mod, --mod-options) and says
// what can be chosen in it.
func layMod(a *app.App, path, options string, prt app.Printer) (*modkit.Mod, stingray.Hash, error) {
	m, err := modkit.Open(path, modkit.OpenOptions{})
	if err != nil {
		return nil, stingray.Hash{}, err
	}
	picks, err := parsePicks(m, options)
	if err != nil {
		m.Close()
		return nil, stingray.Hash{}, err
	}
	prt.Infof("Mod: %v, the work of %v. Please ask before you share what you export from it.", m.Name, m.Who())
	for i, o := range m.Options {
		state := "on"
		if !picks[i].On {
			state = "off"
		}
		prt.Infof("  Option %d: %v (%v)", i+1, o.Name, state)
		for c, choice := range o.Choices {
			mark := " "
			if picks[i].On && picks[i].Choice == c {
				mark = "*"
			}
			prt.Infof("   %v %d=%d %v", mark, i+1, c+1, choice.Name)
		}
	}
	for _, p := range m.Problems {
		prt.Warnf("%v", p)
	}
	as, err := a.LayMod(m.View(picks))
	if err != nil {
		m.Close()
	}
	return m, as, err
}

// parsePicks reads --mod-options: OPTION=CHOICE or OPTION=off, counted from 1.
func parsePicks(m *modkit.Mod, s string) ([]modkit.Pick, error) {
	picks := m.Default()
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		l, r, _ := strings.Cut(part, "=")
		i, err := strconv.Atoi(strings.TrimSpace(l))
		if err != nil || i < 1 || i > len(picks) {
			return nil, fmt.Errorf("--mod-options: %q: the mod has %d options", part, len(picks))
		}
		p := &picks[i-1]
		switch r = strings.ToLower(strings.TrimSpace(r)); r {
		case "off":
			p.On = false
		case "on":
			p.On = true
		default:
			c, err := strconv.Atoi(r)
			if n := len(m.Options[i-1].Choices); err != nil || c < 1 || c > n {
				return nil, fmt.Errorf("--mod-options: %q: use on, off or a choice from 1 to %d", part, n)
			}
			p.On, p.Choice = true, c-1
		}
	}
	return picks, nil
}
