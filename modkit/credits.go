// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package modkit

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Credit is one mod that a mod was made from, newest last.
type Credit struct {
	Name    string `json:"name"`
	Author  string `json:"author,omitempty"`
	Version string `json:"version,omitempty"`
	Page    string `json:"page,omitempty"`
	// What was done to it to get the next one.
	By     string `json:"by,omitempty"`
	With   string `json:"with,omitempty"`
	What   string `json:"what,omitempty"`
	Date   string `json:"date,omitempty"`
	Number int    `json:"changedFiles,omitempty"`
}

const (
	creditFile   = "norftech-credits.json"
	creditText   = "CREDITS - who made this.txt"
	creditFormat = "norftech-mod-credits/1"
)

type chainFile struct {
	Format string   `json:"format"`
	Mods   []Credit `json:"mods"`
}

func readChain(f *file) []Credit {
	var c chainFile
	b, err := readSmall(f)
	if err != nil || json.Unmarshal(b, &c) != nil || c.Format != creditFormat || len(c.Mods) > 100 {
		return nil
	}
	for i := range c.Mods {
		p := &c.Mods[i]
		for _, s := range []*string{&p.Name, &p.Author, &p.Version, &p.By, &p.With, &p.What, &p.Date} {
			*s = oneLine(*s, 300)
		}
		if !strings.HasPrefix(p.Page, "https://www.nexusmods.com/helldivers2/mods/") {
			p.Page = ""
		}
	}
	return c.Mods
}

func oneLine(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		s = string(r[:most]) + "..."
	}
	return s
}

// Page is the mod's page on the web, if the mod tells.
func (m *Mod) Page() string {
	if m.Nexus <= 0 {
		return ""
	}
	return fmt.Sprintf("https://www.nexusmods.com/helldivers2/mods/%d", m.Nexus)
}

// Who is the author as far as the mod tells, for a sentence.
func (m *Mod) Who() string {
	if m.Author == "" {
		return "its author"
	}
	return m.Author
}
