#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
out vec4 color;
uniform vec3 back; // screen colour
void main() {
	color = vec4(back, 1.0);
	gl_FragDepth = 1.0;
}
