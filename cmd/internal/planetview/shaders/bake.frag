#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Pictures of the ground to wrap around a ball: longitude across, latitude up.
in vec2 ndc;
out vec4 color;
uniform vec4 part;   // corner and size of this tile, 0 to 1
uniform int picture; // 0 colour, 1 bumps, 2 lights
uniform float lights_scale;

#include "screencolor.glsl"
#include "planet_surface.glsl"
#include "regions.glsl"

void main() {
	vec2 at = part.xy + part.zw * (ndc * 0.5 + 0.5);
	float lon = (at.x * 2.0 - 1.0) * PI, lat = (at.y - 0.5) * PI;
	vec3 east = vec3(-sin(lon), cos(lon), 0.0);
	Spot q;
	q.p = vec3(cos(lat) * cos(lon), cos(lat) * sin(lon), sin(lat));
	vec3 north = cross(q.p, east);
	q.dx = east * cos(lat) * dFdx(lon);
	q.dy = north * dFdy(lat);
	vec2 uv = globeUV(q.p);
	Ground g = groundAt(q, uv, vec2(dFdx(at.x), 0.0), vec2(0.0, -dFdy(at.y)));
	if (picture == 0) {
		color = vec4(withRegions(g.color, q), 1.0);
	} else if (picture == 1) {
		color = vec4(normalize(vec3(dot(g.normal, east), dot(g.normal, north), dot(g.normal, q.p))) * 0.5 + 0.5, 1.0);
	} else {
		color = vec4(toScreen(g.lights * lights_scale), 1.0);
	}
}
