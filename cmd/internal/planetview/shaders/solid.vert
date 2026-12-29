#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
layout(location = 0) in vec3 position;
layout(location = 1) in vec3 normal;
layout(location = 2) in vec2 on_face;
uniform mat4 view_projection, place;
out vec3 world, turned;
out vec2 face;
void main() {
	vec4 p = place * vec4(position, 1.0);
	world = p.xyz;
	turned = mat3(place) * normal;
	face = on_face;
	gl_Position = view_projection * p;
}
