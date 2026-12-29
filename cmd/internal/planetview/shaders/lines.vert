#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
layout(location = 0) in vec2 at;
layout(location = 1) in vec2 along; // map units from the start; side, -1 to 1
layout(location = 2) in vec4 tint;
uniform mat4 view_projection;
out vec2 way;
out vec4 line_color;
void main() {
	way = along;
	line_color = tint;
	gl_Position = view_projection * vec4(at, 0.0, 1.0);
}
