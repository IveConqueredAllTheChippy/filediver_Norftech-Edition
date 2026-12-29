#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Small models: brighter where they turn away, as the game's hologram_fresnel shader does.
// Glass blocks also show their edges.
in vec3 world, turned;
in vec2 face;
out vec4 result;
uniform vec3 eye;
uniform vec3 color; // screen
uniform bool glass;
void main() {
	vec3 view = normalize(eye - world);
	float turn = abs(dot(normalize(turned), view));
	float rim = clamp((1.0 - turn - 0.6) * 2.5, 0.0, 1.0);
	if (glass) {
		vec2 d = min(face, 1.0 - face) / max(fwidth(face), vec2(1e-5));
		float edge = 1.0 - smoothstep(0.5, 1.6, min(d.x, d.y));
		float a = 0.36 + 0.3 * edge;
		result = vec4(mix(color, vec3(1.0), 0.08 + 0.3 * edge) * a, a);
		return;
	}
	result = vec4(min(color * (0.62 + 0.3 * turn) + rim * 0.45, vec3(1.0)), 1.0) * 0.96;
}
