#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The square the galaxy lies on. DISC is its half size in map units, as in the game.
const float DISC = 1.2;
uniform mat4 view_projection;
out vec2 place; // map units, -1 to 1 for the galaxy itself
void main() {
	place = vec2(gl_VertexID % 2, gl_VertexID / 2) * 2.0 * DISC - DISC;
	gl_Position = view_projection * vec4(place, 0.0, 1.0);
}
