// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

//go:build !windows

package main

import "errors"

func openCUDA() (cudaAPI, error) { return nil, errors.New("GPU backend is only built for Windows") }
