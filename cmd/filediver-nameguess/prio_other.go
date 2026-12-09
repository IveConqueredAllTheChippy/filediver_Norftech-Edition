// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

//go:build !windows

package main

func setPriority(level string) string { return "priority: unchanged (not Windows)" }
func lowPriority() string             { return setPriority("idle") }
