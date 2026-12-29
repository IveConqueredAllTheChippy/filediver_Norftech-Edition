#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Supply lines: dashes that slide along the way. Attacks (alpha over 1) are solid with a
// brighter pulse running to the target.
in vec2 way;
in vec4 line_color;
out vec4 color;
uniform float time;
uniform float dash; // map units
void main() {
	float side = 1.0 - smoothstep(0.5, 1.0, abs(way.y));
	float at = fract(way.x / dash - time * 0.7);
	float a = min(line_color.a, 1.0);
	if (line_color.a > 1.0) a *= 0.35 + 0.65 * smoothstep(0.0, 0.9, at) * (1.0 - smoothstep(0.93, 1.0, at));
	else a *= smoothstep(0.0, 0.08, at) * (1.0 - smoothstep(0.5, 0.58, at));
	color = vec4(line_color.rgb, a * side);
}
