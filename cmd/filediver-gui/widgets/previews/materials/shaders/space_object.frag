#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// What hangs in the sky besides planets (FORK.md 276-278, space_object_material.go): moons and
// asteroids, gas giants, rings and suns, after the game's shaders of 2026-12-10. The light
// hangs above the viewer's left shoulder as in planet.frag. Left out: the shadows and shine
// of other planets, and the glint around things that stand before the sun.
#include "screencolor.glsl"

in vec3 fragPosition;
in vec3 objPosition;
in vec2 fragUV0;
in vec2 fragUV1;
in vec2 fragUV2;
in mat3 dbg_fragTBN;
out vec4 fragColor;

uniform vec3 viewPosition;
uniform int space_kind; // spaceKind in space_object_material.go

// moons
uniform sampler2DArray noise_array;
uniform sampler2D biome_a_66e90b33; // slopes xy, two heights
uniform sampler2D biome_b_66e90b33;
uniform sampler2D moon_lut;
uniform float mask_scale, mask_variation, mask_sharpness_biome, mask_sharpness_lut;
uniform float biome_a_tile, biome_b_tile, normal_intensity_biome_a, normal_intensity_biome_b;
uniform float lut_mix_biome_a, lut_mix_biome_b, lut_contrast, lut_offset, bc_multiplier;
uniform float lava_contrast, lava_offset, lava_temperature;
// gas giants
uniform sampler2D flow_map_fad03be1;
uniform sampler2D dir_map_fad03be1;
uniform sampler2D data_map_fad03be1; // brightness, contrast, glow
uniform sampler2D gas_giant_lookup;
uniform float turbulence, coriolis_offset, coriolis_force, jacobi_falloff, lookup_weight, height_contrast;
uniform float glow_contrast, glow_offset, glow_temperature;
// both
uniform float ambient_amoint, glow_intensity; // spelled as in the game
// rings
uniform sampler2D ring_lut;
uniform vec3 emissive_color;
uniform float emissive_strength;
// suns
uniform vec3 self_emissive_color;
uniform float self_emissive_intensity;
uniform sampler2D flare_noise;
uniform vec4 noise_channel, noise_channel_02;
uniform vec2 flare_noise_tile, flare_noise_tile_02;
uniform float remap_min_value, uv_exp, flare_tex_exp, emissive_inner_exp, emissive_outer_exp;
uniform sampler2D ring_noise;
uniform float ring_thickness, ring_sharpness, ring_power, noise_floor, noise_power;

const float PI = 3.14159265358979;
const float SUN = 1.4;         // their colours are brighter than the planets'
const float GAME = SUN * PI / 10.0; // the game's sun on these things is 10 strong

float sat(float x) { return clamp(x, 0.0, 1.0); }

// Colour of glowing stone at a temperature in kelvin, none below 870 (the game's own fit).
vec3 hot(float t) {
	if (t < 870.0) return vec3(0);
	float u = (0.860117757 + 1.54118254e-4 * t + 1.28641212e-7 * t * t) / (1.0 + 8.42420235e-4 * t + 7.08145163e-7 * t * t);
	float v = (0.317398726 + 4.22806245e-5 * t + 4.20481691e-8 * t * t) / (1.0 - 2.89741816e-5 * t + 1.61456053e-7 * t * t);
	float d = 2.0 * u - 8.0 * v + 4.0, x = 3.0 * u / d, y = 2.0 * v / d;
	vec3 xyz = vec3(x / y, 1.0, (1.0 - x - y) / y);
	return sqrt(t) * vec3(dot(vec3(3.240454, -1.537138, -0.498531), xyz),
		dot(vec3(-0.969266, 1.876011, 0.041556), xyz), dot(vec3(0.055643, -0.204026, 1.057225), xyz));
}

vec3 bent(vec3 n, vec2 uv, vec2 slope) {
	vec3 px = dFdx(fragPosition), py = dFdy(fragPosition);
	vec2 ux = dFdx(uv), uy = dFdy(uv);
	float turn = ux.x * uy.y - ux.y * uy.x;
	if (abs(turn) < 1e-14) return n;
	vec3 t = normalize((px * uy.y - py * ux.y) * sign(turn)), b = normalize((py * ux.x - px * uy.x) * sign(turn));
	slope /= sqrt(max(1.0 - dot(slope, slope), 0.05));
	return normalize(n - t * slope.x - b * slope.y);
}

vec3 lit(vec3 albedo, vec3 n, vec3 v, vec3 l, float rough) {
	float a = max(rough * rough, 0.03), a2 = a * a, ndl = sat(dot(n, l)), ndv = abs(dot(n, v)) + 1e-5;
	vec3 h = normalize(l + v);
	float ndh = sat(dot(n, h)), q = ndh * ndh * (a2 - 1.0) + 1.0;
	float f = mix(albedo.r, 1.0, pow(1.0 - sat(dot(v, h)), 5.0));
	float shine = f * a2 / (q * q) * 0.25 / ((ndl * (1.0 - a * 0.5) + a * 0.5) * (ndv * (1.0 - a * 0.5) + a * 0.5));
	return albedo * SUN * ndl * (1.0 + shine);
}

vec4 biome(vec2 uv, float a) {
	vec4 m = vec4(0);
	vec2 dx = dFdx(uv), dy = dFdy(uv);
	if (a > 0.0) m += a * (textureGrad(biome_a_66e90b33, uv * biome_a_tile, dx * biome_a_tile, dy * biome_a_tile) - vec4(0.5, 0.5, 0, 0))
		* vec4(vec2(normal_intensity_biome_a), 1, 1);
	if (a < 1.0) m += (1.0 - a) * (textureGrad(biome_b_66e90b33, uv * biome_b_tile, dx * biome_b_tile, dy * biome_b_tile) - vec4(0.5, 0.5, 0, 0))
		* vec4(vec2(normal_intensity_biome_b), 1, 1);
	return m;
}

vec3 moon(vec3 n, vec3 v, vec3 l) {
	float noise = texture(noise_array, vec3(objPosition.xy * mask_scale + mask_variation, 0)).r - 0.5;
	float spread = sat(noise * mask_sharpness_lut + 0.5), a = sat(noise * mask_sharpness_biome + 0.5);
	// The mesh has one layout per half.
	float first = 1.0 - sat(fragUV0.y * 65.0 - 32.5);
	vec4 m1 = biome(fragUV1, a), m2 = biome(fragUV2, a);
	vec2 heights = mix(m2.zw, m1.zw, first);
	n = normalize(mix(bent(n, fragUV2, m2.xy), bent(n, fragUV1, m1.xy), first));
	float h = mix(heights.x, heights.y, mix(lut_mix_biome_b, lut_mix_biome_a, a));
	float x = spread + h - 0.5, c = 1.0 + abs(lut_contrast), top = sat(lut_offset * 2.0 - 1.0);
	float y = sat(lut_offset * 2.0) * pow(abs(h), lut_contrast < 0.0 ? 1.0 / c : c) * (1.0 - top) + top;
	vec3 albedo = textureLod(moon_lut, vec2(x, y), 0.0).rgb;
	float heat = 1.0 - sat(h * lava_contrast + lava_offset);
	vec3 col = lit(albedo, n, v, l, sat(x * 0.2 + 1.0) * 0.955 + 0.045) + ambient_amoint * GAME * albedo;
	return col * bc_multiplier + heat * hot(heat * lava_temperature) * glow_intensity * albedo * GAME;
}

vec3 gasGiant(vec3 n, vec3 v, vec3 l) {
	vec2 uv = fragUV0, dx = dFdx(uv), dy = dFdy(uv);
	dx.x -= round(dx.x); dy.x -= round(dy.x);
	float wide = 1.0 / (255.0 * (1.0 - abs(uv.y - 0.5)) + 1.0), falloff = 1.0;
	dx *= 4.0 * wide + 1.0; dy *= 4.0 * wide + 1.0;
	for (int i = 0; i < 16; i++) { // the winds carry the clouds along; one moment of them
		vec2 flow = textureGrad(flow_map_fad03be1, uv, dx, dy).yx - 0.5;
		float dir = textureGrad(dir_map_fad03be1, uv, dx, dy).r;
		uv += 0.5 * (flow * vec2(wide, 1.0 / 128.0) * falloff * turbulence + vec2((dir + coriolis_offset) * coriolis_force, 0.0));
		falloff *= jacobi_falloff;
	}
	vec3 d = textureGrad(data_map_fad03be1, uv, dx, dy).rgb;
	float band = sat(mix(d.z, uv.y, lookup_weight));
	vec3 albedo = textureLod(gas_giant_lookup, vec2(band + fragUV0.x, band), 0.0).rgb * (d.x * 0.9 + 0.1);
	albedo = pow(albedo, vec3(height_contrast * (d.y - 0.5) + 1.5));
	float heat = 1.0 - sat(d.z * glow_contrast + glow_offset);
	return lit(albedo, n, v, l, d.x * d.x * 0.3 + 0.5) + ambient_amoint * GAME * albedo
		+ heat * hot(heat * glow_temperature) * glow_intensity * albedo * GAME;
}

vec4 ring(vec3 n, vec3 v, vec3 l) {
	vec4 c = texture(ring_lut, fragUV0);
	float thin = (1.0 - c.a) * 0.7 + 0.1, ndl = sat(dot(n, l)), through = sat(-dot(v, l));
	vec3 col = c.rgb * (SUN * ndl + 0.1 * GAME);
	float q = 1.0 - 0.8704 * through * through; // sunlight that comes through the dust
	col += c.rgb * c.rgb * 0.6 * thin / (PI * q * q) * PI * SUN;
	col += emissive_color * emissive_strength * GAME;
	return vec4(col * c.a, c.a);
}

// Light far too bright for a screen: its colour at the edges, white in the middle.
vec3 glare(vec3 c) { return 1.0 - exp(-c); }

vec3 flare(vec2 uv) {
	float x = uv.x * (1.0 - remap_min_value) + remap_min_value;
	float far = dot(normalize(noise_channel_02), texture(flare_noise, vec2(pow(x + 0.35, uv_exp) * flare_noise_tile_02.x,
		(uv.y + 0.75) * floor(flare_noise_tile_02.y))));
	float near = dot(normalize(noise_channel), texture(flare_noise, vec2(pow(x, uv_exp), uv.y) * flare_noise_tile));
	float f = pow(sat(near * (1.0 - far) + far), flare_tex_exp);
	float strength = pow(max(f, 1e-6), mix(emissive_outer_exp, emissive_inner_exp, uv.x));
	vec3 rim = 0.01 * sqrt(self_emissive_color);
	return mix(rim, self_emissive_color, f) * strength * pow(x, 21.0) * self_emissive_intensity;
}

vec3 halo(vec2 uv) {
	float f = pow(sat((texture(ring_noise, uv).r - noise_floor) / max(1.0 - noise_floor, 0.001)), noise_power);
	float across = 1.0 - abs(uv.x - 0.5) * 2.0;
	return self_emissive_color * self_emissive_intensity * f * pow(sat((across - 1.0 + ring_thickness) * ring_sharpness), ring_power);
}

void main() {
	vec3 v = normalize(viewPosition - fragPosition);
	vec3 n = normalize(dbg_fragTBN[2]);
	vec3 right = normalize(cross(vec3(0, 1, 0), v) + vec3(1e-5, 0, 0));
	vec3 l = normalize(v + cross(v, right) * 0.7 - right * 0.9);
	switch (space_kind) {
	case 1: fragColor = vec4(toScreen(moon(n, v, l)), 1); return;
	case 2: fragColor = vec4(toScreen(gasGiant(n, v, l)), 1); return;
	case 3: {
		vec4 c = ring(dot(n, v) < 0.0 ? -n : n, v, l);
		fragColor = vec4(toScreen(c.rgb / max(c.a, 1e-4)) * c.a, c.a);
		return;
	}
	case 4: fragColor = vec4(toScreen(glare(self_emissive_color * (1.0 + 3.0 * pow(abs(dot(n, v)), 2.0)))), 1); return;
	case 5: fragColor = vec4(toScreen(glare(flare(fragUV0))), 0); return;
	case 6: fragColor = vec4(toScreen(glare(halo(fragUV0))), 0); return;
	}
}
