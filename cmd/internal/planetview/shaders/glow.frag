#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The glow of the air around the globe, added over what is behind it.
in vec2 ndc;
out vec4 color;

uniform mat4 view_projection;
uniform mat4 inverse_view_projection;
uniform vec3 eye;
uniform vec3 center;
uniform float radius;
uniform vec3 sun;
uniform vec3 atmosphere;
uniform vec3 background; // linear

#include "screencolor.glsl"

void main() {
	vec4 far = inverse_view_projection * vec4(ndc, 1.0, 1.0);
	vec3 dir = normalize(far.xyz / far.w - eye);
	vec3 from = (eye - center) / radius;
	float b = dot(from, dir);
	vec3 nearest = from - b * dir;
	float d = length(nearest);
	if (d < 1.0 - fwidth(d) || b > 0.0) discard;
	float side = clamp(0.6 + 0.5 * dot(nearest / d, sun), 0.0, 1.0);
	vec3 glow = atmosphere * 0.22 * exp(-max(d - 1.0, 0.0) * 14.0) * side;
	color = vec4(toScreen(background + glow) - toScreen(background), 0.0);
	vec4 at = view_projection * vec4(center + nearest * radius, 1.0);
	gl_FragDepth = clamp(at.z / at.w * 0.5 + 0.5, 0.0, 1.0);
}
