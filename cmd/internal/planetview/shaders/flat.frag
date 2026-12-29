#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// A flat map: every pixel already knows its place on the globe. Lit straight from above
// everywhere, so the colours are the surface's own.
in vec3 dir;
out vec4 color;

#include "screencolor.glsl"
#include "planet_surface.glsl"
#include "regions.glsl"

void main() {
	Spot q = spotOf(normalize(dir));
	color = vec4(withRegions(planetSurface(q, q.p, q.p, true, true), q), 1.0);
}
