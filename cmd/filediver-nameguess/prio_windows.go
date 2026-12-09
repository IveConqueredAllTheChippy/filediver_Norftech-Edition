// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

//go:build windows

package main

import "syscall"

// setPriority sets the Windows priority class of this process: idle, below, normal.
func setPriority(level string) string {
	cls := map[string]uintptr{"idle": 0x40, "below": 0x4000, "normal": 0x20}[level]
	if cls == 0 {
		return "unknown priority " + level
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	h, _, _ := k.NewProc("GetCurrentProcess").Call()
	r, _, err := k.NewProc("SetPriorityClass").Call(h, cls)
	if r == 0 {
		return "could not set priority: " + err.Error()
	}
	return "priority: " + level
}

// lowPriority puts the whole process in the Windows "idle" priority class,
// so it only uses CPU time nothing else wants.
func lowPriority() string { return setPriority("idle") }
