// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

//go:build linux && glibcshim

package main

// Lets a binary built on a newer Linux (glibc 2.38+) start on an older one (glibc 2.35, Ubuntu 22.04):
// the two symbols that would otherwise bind to GLIBC_2.38 are provided here / bound to their old versions.
// Build with: -tags glibcshim -ldflags "-extldflags '-Wl,--wrap=fmodf'"

/*
#include <stdarg.h>
extern int vsscanf(const char *s, const char *fmt, __builtin_va_list ap);
__asm__(".symver fmodf_old,fmodf@GLIBC_2.2.5");
extern float fmodf_old(float, float);
float __wrap_fmodf(float a, float b) { return fmodf_old(a, b); }
int __isoc23_sscanf(const char *s, const char *fmt, ...) {
	va_list ap; va_start(ap, fmt); int r = vsscanf(s, fmt, ap); va_end(ap); return r;
}
*/
import "C"
