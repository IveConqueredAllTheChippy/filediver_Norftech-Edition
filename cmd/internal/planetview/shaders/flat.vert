#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
layout(location = 0) in vec2 place;
layout(location = 1) in vec3 direction; // on the unturned globe
uniform vec4 fit; // scale xy, offset xy
uniform mat3 turn;
out vec3 dir;
void main() {
	dir = turn * direction;
	gl_Position = vec4(place * fit.xy + fit.zw, 0.0, 1.0);
}
