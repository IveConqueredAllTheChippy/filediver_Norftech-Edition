// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// detach makes the add-on a session of its own, so it keeps running when Filediver is closed.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func hideConsole(cmd *exec.Cmd) {}

// killTree stops p (on Windows also the programs it started).
func killTree(p *os.Process) { p.Kill() }
