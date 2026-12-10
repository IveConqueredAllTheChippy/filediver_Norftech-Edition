#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Fullscreen triangle, no vertex buffer.
out vec2 screenUV;

void main() {
    vec2 pos = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
    screenUV = pos;
    gl_Position = vec4(pos * 2.0 - 1.0, 1.0, 1.0);
}
