#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// A planet's shadow in the dust: a patch reaching away from the middle of the galaxy.
layout(location = 0) in vec4 planet; // place, radius (map units)
flat out vec4 caster;
out vec2 place;
void main() {
	vec2 away = length(planet.xy) > 1e-4 ? normalize(planet.xy) : vec2(1, 0);
	vec2 corner = vec2(gl_VertexID % 2, gl_VertexID / 2);
	float reach = 0.26, wide = planet.z + 0.1;
	place = planet.xy + away * (corner.x * (reach + planet.z) - planet.z) + vec2(-away.y, away.x) * (corner.y * 2.0 - 1.0) * wide;
	caster = planet;
	gl_Position = vec4(place / 1.2 * vec2(1, -1), 0.0, 1.0);
}
