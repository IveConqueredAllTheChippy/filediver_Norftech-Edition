#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// How much of the light from the middle passes the planet. Soft at the sides, gone after a
// short way (planet_shadow_distance_falloff).
flat in vec4 caster;
in vec2 place;
out vec4 color;
uniform vec2 planet_shadow_distance_falloff;
void main() {
	const float UNIT = 2.4; // the settings count in parts of the whole square
	vec2 to_planet = caster.xy - place;
	float d = length(to_planet), r = caster.z;
	vec2 to_light = -normalize(place);
	float shade = 0.0;
	if (dot(to_light, to_planet) > 0.0 && length(caster.xy) > r) {
		float apart = d > r ? asin(r / d) - acos(clamp(dot(to_planet / d, to_light), -1.0, 1.0)) : 6.28;
		float soft = clamp(apart * 8.0 * (1.0 + 10.0 * length(place) / UNIT), 0.0, 1.0);
		soft *= soft * (3.0 - 2.0 * soft);
		shade = soft * pow(clamp(1.0 - (d - r) / UNIT / planet_shadow_distance_falloff.x, 0.0, 1.0), planet_shadow_distance_falloff.y);
	}
	color = vec4(vec3(1.0 - shade), 1.0);
}
