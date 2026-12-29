#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The galaxy: dust, four layers of stars that slide against each other, a bright middle and
// the shadows of the planets. Follows the game's hologram_galaxy shader.
in vec2 place;
out vec4 color;

uniform sampler2D galaxy_shape; // r: dust, g: stars
uniform sampler2D galaxy_dust;
uniform sampler2D galaxy_stars;
uniform sampler2D shadows;
uniform vec3 eye;
uniform vec3 dust_color, star_color, dust_fbm;
uniform vec4 star_opacities;
uniform float dust_opacity, galaxy_thickness, star_tiling_amount, dust_tiling_amount;
uniform float center_light_intensity, center_light_distance_mult, center_light_distance_falloff;
uniform float shadow_intensity, brightness;

#include "screencolor.glsl"

void main() {
	vec2 uv = vec2(place.x, -place.y) / 2.4 + 0.5;
	vec3 view = normalize(eye - vec3(place, 0.0));
	vec2 slide = vec2(-view.x, view.y) * galaxy_thickness * star_tiling_amount;
	vec2 shape = texture(galaxy_shape, uv).rg;

	// Three sizes of dust sit in the picture's channels. Which of them count is set by the shape.
	vec3 weight = shape.r * dust_fbm;
	weight = clamp(weight / max(weight.x + weight.y + weight.z, 0.001), 0.0, 1.0);
	float dust = dot(weight, texture(galaxy_dust, uv * dust_tiling_amount).rgb);
	dust = mix(dust, dust * 0.5 + 0.5, shape.r) * shape.r;

	vec2 at = uv * star_tiling_amount;
	vec4 layers = vec4(texture(galaxy_stars, at).r, texture(galaxy_stars, at + slide * 0.055).g,
		texture(galaxy_stars, at + slide * 0.1117).b, texture(galaxy_stars, at + slide * 0.1667).a);
	float stars = clamp(dot(shape.g * layers, star_opacities), 0.0, 1.0);

	float far = length(uv - 0.5) * 2.0;
	float light = pow(1.0 / (1.0 + far * center_light_distance_mult), center_light_distance_falloff);
	float cover = (1.0 - stars) * dust_opacity * dust;
	light = max(light, min(shape.g * cover, 0.1)) * center_light_intensity;
	float shade = mix(1.0, texture(shadows, uv).r, shadow_intensity);
	float alpha = cover + stars;
	vec3 c = mix(dust_color * shade * light, star_color, stars / max(alpha, 0.001));

	// The hologram's soft end, instead of the square's edge.
	alpha *= 1.0 - smoothstep(0.98, 1.19, length(place));
	color = vec4(toScreen(c * brightness), clamp(alpha, 0.0, 1.0));
}
