// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package imutils

// FORK.md 288: Dear ImGui reads the text of these calls as a printf format.
// A "%" in it (a mod's "100% new", a folder's name, "30% damage") printed
// rubbish or ended the program. These show any text as it is. Use them for
// every text that is not written out in the code.

import (
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
)

func plain(s string) string { return strings.ReplaceAll(s, "%", "%%") }

func SetTooltip(s string)                  { imgui.SetTooltip(plain(s)) }
func SetItemTooltip(s string)              { imgui.SetItemTooltip(plain(s)) }
func Text(s string)                        { imgui.TextUnformatted(s) }
func TextColored(col imgui.Vec4, s string) { imgui.TextColored(col, plain(s)) }
func TextDisabled(s string)                { imgui.TextDisabled(plain(s)) }
func TextWrapped(s string)                 { imgui.TextWrapped(plain(s)) }
func BulletText(s string)                  { imgui.BulletText(plain(s)) }
