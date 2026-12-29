#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The gloom: two sizes of spore clouds that drift over each other, where gloomMap says so.
// Follows the game's hologram_gloom_base shader with the settings of the galaxy table.
in vec2 place;
out vec4 color;
uniform sampler2D gloom; // amount, row 0 at the bottom
uniform sampler2D spore_noise, perlin_noise;
uniform float time, brightness;
#include "screencolor.glsl"

const vec3 TINT = vec3(0.82, 0.45, 0.0);

void main() {
	float amount = texture(gloom, place / 2.4 + 0.5).r * (1.0 - smoothstep(0.98, 1.1, length(place)));
	if (amount < 0.004) discard;
	vec2 uv = vec2(place.x, -place.y) / 2.4 + 0.5;
	float t = time * 0.005;
	vec2 push = texture(perlin_noise, uv * 3.0 * vec2(0.5, -0.5) + t * vec2(0.5, -0.5)).xy - 0.5;
	vec3 large = texture(spore_noise, clamp(uv + push * 0.05, 0.0, 1.0)).rgb;
	vec3 small = texture(spore_noise, uv * 9.0 + t * vec2(-0.5, -0.5)).rgb;
	vec3 both = large * small;
	vec3 s = clamp(1.5 * clamp(both, 0.5, 1.0), 0.0, 1.0) + clamp(both.y, 0.0, 1.0);
	vec3 light = TINT * 0.07 * s.x * s.y * s.z * amount;
	float a = amount * 0.98;
	color = vec4(toScreen(light * brightness * 1.25), a);
}
