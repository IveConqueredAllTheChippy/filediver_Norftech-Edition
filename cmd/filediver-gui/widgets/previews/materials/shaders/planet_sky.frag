#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// The sky of a planet, and space (FORK.md 279). Sunlight scattered once on its way through the
// air, the textbook way (Nishita), with the game's settings for the planet's air: how much its
// gas and dust scatter, their tints for the hour, the glow around the sun, the saturation.
// How the game puts these together was not read, only its settings were; its clouds are left out.
in vec2 screenUV;
out vec4 fragColor;

uniform mat3 invViewRot;
uniform vec2 tanHalfFov; // x: horizontal, y: vertical
uniform samplerCube backdrop; // the game's picture of space, z up
uniform bool planet;
uniform vec3 rayleigh, rayleigh_tint; // per million metres
uniform float mie, mie_height;        // per million metres, metres
uniform vec3 mie_tint;
uniform float phase, saturation, minimum_light;
uniform vec3 sun; // direction to the sun, or by night to a moon; y up
uniform float star_size; // a pixel's width at arm's length
uniform float sun_power, disc, stars, exposure;

const float PI = 3.14159265358979;
const float GROUND = 6360e3, TOP = 6460e3, GAS_HEIGHT = 7994.0; // Earth's

// Where a ray from p leaves a ball, x < 0 if it misses.
vec2 hitBall(vec3 p, vec3 d, float r) {
	float b = dot(p, d), h = b * b - dot(p, p) + r * r;
	if (h < 0.0) return vec2(-1);
	h = sqrt(h);
	return vec2(-b - h, -b + h);
}

vec2 density(vec3 p) {
	float h = max(length(p) - GROUND, 0.0);
	return exp(-h / vec2(GAS_HEIGHT, mie_height));
}

vec3 through(vec2 depth) { // depth: metres of ground air and dust
	return exp(-(rayleigh * depth.x + mie * 1.1 * depth.y) * 1e-6);
}

// The picture of space holds its mist but no stars, so these are made up: at most one in every
// cell of a grid laid over the six sides of a box.
vec3 starsAt(vec3 d) {
	const float CELLS = 48.0;
	vec3 a = abs(d);
	float side = a.x > a.y && a.x > a.z ? 0.0 : a.y > a.z ? 2.0 : 4.0;
	vec3 q = side == 0.0 ? d.yzx : side == 2.0 ? d.zxy : d.xyz;
	side += float(q.z > 0.0);
	vec2 at = (q.xy / abs(q.z) + 1.0) * 0.5 * CELLS, cell = floor(at);
	uvec3 h = uvec3(cell, side) * uvec3(1597334677u, 3812015801u, 2798796415u);
	h = (h.x ^ h.y ^ h.z) * uvec3(1597334677u, 3812015801u, 2798796415u);
	h = (h ^ (h.yzx >> 15)) * 2246822519u;
	vec3 r = vec3(h ^ (h >> 13)) / 4294967295.0;
	if (r.z < 0.55) return vec3(0);
	float bright = pow((r.z - 0.55) / 0.45, 7.0) * 3.0 + 0.12;
	vec2 off = (cell + 0.15 + 0.7 * r.xy - at) * 2.0 / CELLS;
	float away = length(off) / max(star_size, 0.0006); // in pixels
	return mix(vec3(1.0, 0.8, 0.6), vec3(0.7, 0.82, 1.0), fract(r.x * 61.0)) * bright * exp(-away * away * 1.5);
}

vec3 space(vec3 d) { return textureLod(backdrop, vec3(d.x, -d.z, d.y), 0.0).rgb + starsAt(d); }

vec3 planetSky(vec3 d) {
	vec3 eye = vec3(0, GROUND + 200.0, 0);
	vec2 ground = hitBall(eye, d, GROUND);
	bool down = ground.x > 0.0;
	float end = down ? ground.x : hitBall(eye, d, TOP).y;
	vec2 depth = vec2(0);
	vec3 gas = vec3(0), dust = vec3(0);
	const int STEPS = 20, SUN_STEPS = 6;
	float at = 0.0;
	for (int i = 0; i < STEPS; i++) { // short steps near the eye, where the air is thick
		float next = end * pow(float(i + 1) / float(STEPS), 2.0), len = next - at;
		vec3 p = eye + d * (at + len * 0.5);
		vec2 here = density(p) * len;
		float out_ = hitBall(p, sun, TOP).y;
		vec2 to_sun = vec2(0);
		for (int j = 0; j < SUN_STEPS; j++)
			to_sun += density(p + sun * out_ * (float(j) + 0.5) / float(SUN_STEPS)) * out_ / float(SUN_STEPS);
		vec3 seen = through(depth + here * 0.5);
		vec3 lit = max(through(to_sun), vec3(minimum_light)) * seen;
		gas += lit * here.x;
		dust += lit * here.y;
		depth += here;
		at = next;
	}
	float c = dot(d, sun), g = min(phase, 0.95);
	float gas_phase = 3.0 / (16.0 * PI) * (1.0 + c * c);
	float dust_phase = 3.0 / (8.0 * PI) * (1.0 - g * g) * (1.0 + c * c) / ((2.0 + g * g) * pow(1.0 + g * g - 2.0 * g * c, 1.5));
	vec3 sky = (gas * rayleigh * rayleigh_tint * gas_phase + dust * mie * mie_tint * dust_phase) * 1e-6 * sun_power;
	sky = max(mix(vec3(dot(sky, vec3(0.2126, 0.7152, 0.0722))), sky, saturation), 0.0);
	vec3 clear = through(depth);
	if (down) return sky + clear * 0.12 / PI * (sun.y + 0.1) * sun_power * through(density(eye) * GAS_HEIGHT / max(sun.y, 0.05));
	sky += clear * space(d) * stars;
	return sky + clear * mie_tint * smoothstep(0.99990, 0.99996, c) * disc * sun_power;
}

void main() {
	vec2 ndc = screenUV * 2.0 - 1.0;
	vec3 d = normalize(invViewRot * vec3(ndc * tanHalfFov, -1.0));
	vec3 c = planet ? planetSky(d) : space(d);
	c *= exposure;
	// Bright light goes to white instead of to a flat, loud colour.
	float most = max(max(c.r, max(c.g, c.b)), 1e-6), shown = 1.0 - exp(-most);
	c = mix(c / most * shown, 1.0 - exp(-c), 0.6);
	c = mix(c, vec3(shown), 0.7 * smoothstep(1.5, 8.0, most));
	c = pow(c, vec3(1.0 / 2.2));
	float noise = fract(sin(dot(gl_FragCoord.xy, vec2(12.9898, 78.233))) * 43758.5453);
	fragColor = vec4(c + (noise - 0.5) / 255.0, 1.0);
}
