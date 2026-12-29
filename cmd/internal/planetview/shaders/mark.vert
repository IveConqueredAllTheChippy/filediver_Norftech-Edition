#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// A flat piece from its corner and two sides.
uniform mat4 view_projection;
uniform vec3 corner, right, up, lean;
out vec2 at;
void main() {
	at = vec2(gl_VertexID % 2, gl_VertexID / 2);
	gl_Position = view_projection * vec4(corner + right * at.x + up * at.y + lean * at.x * at.y, 1.0);
}
