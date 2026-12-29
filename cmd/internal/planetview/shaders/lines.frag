#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Supply lines: a bright core with a soft glow. Attacks (alpha over 1) have a brighter pulse
// running to the target.
in vec2 way;
in vec4 line_color;
out vec4 color;
uniform float time;
uniform float dash; // map units
void main() {
	float d = abs(way.y), pixel = max(fwidth(way.y), 1e-5);
	float core = 1.0 - smoothstep(max(0.13, 0.7 * pixel) - 0.5 * pixel, max(0.13, 0.7 * pixel) + 0.5 * pixel, d);
	float glow = 0.5 * (1.0 - d) * (1.0 - d);
	float at = fract(way.x / dash - time * 0.7);
	bool attack = line_color.a > 1.0;
	float a = attack ? 0.3 + 0.7 * (line_color.a - 1.0) : line_color.a;
	if (attack) core *= 0.35 + 0.65 * smoothstep(0.0, 0.9, at) * (1.0 - smoothstep(0.93, 1.0, at));
	color = vec4(mix(line_color.rgb, vec3(1), 0.35 * core), a * max(core, glow));
}
