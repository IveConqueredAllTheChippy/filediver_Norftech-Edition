#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The globe is not a mesh: each pixel's ray is met with an exact ball, so its edge is
// round at any size.
in vec2 ndc;
out vec4 color;

uniform mat4 view_projection;
uniform mat4 inverse_view_projection;
uniform vec3 eye;
uniform vec3 center;
uniform float radius;
uniform mat3 world_to_planet;
uniform vec3 sun; // world

#include "screencolor.glsl"
#include "planet_surface.glsl"
#include "regions.glsl"

void main() {
	vec4 far = inverse_view_projection * vec4(ndc, 1.0, 1.0);
	vec3 dir = normalize(far.xyz / far.w - eye);
	vec3 from = (eye - center) / radius;
	float b = dot(from, dir);
	float miss = length(from - b * dir); // how near the ray passes the middle; 1 = the edge
	float pixel = fwidth(miss);
	float h = sqrt(max(1.0 - miss * miss, 0.0));
	vec3 hit = from + dir * (-b - h);
	if (miss > 1.0) hit = normalize(from - b * dir);
	Spot q = spotOf(world_to_planet * hit);
	if (miss > 1.0 + pixel || b > 0.0) discard;

	vec3 col = planetSurface(q, world_to_planet * -dir, world_to_planet * sun, false, true);
	float cover = 1.0 - smoothstep(1.0 - pixel, 1.0, miss);
	color = vec4(withRegions(col, q), 1.0) * cover;

	vec4 at = view_projection * vec4(center + hit * radius, 1.0);
	gl_FragDepth = clamp(at.z / at.w * 0.5 + 0.5, 0.0, 1.0);
}
