// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// A planet as seen from the ship: the ground of planet_surface.glsl (include it first) under
// its haze and clouds (FORK.md 275), after the game's mission_planet shader of 2026-12-10.
// Clouds stand still, and the light and shadow of other planets are left out.
uniform sampler2D cloud_mask; // tilt xy, height, density
uniform float cloud_amount, cloud_contrast, tile_factor_clouds_edges, tile_factor_clouds_inside;
uniform float fog_height, fog_intesity; // spelled as in the game
uniform vec3 cloud_color, fog_color_hax;

// The game's cloud layer is 5 units up and throws its shadow from 10; the planet's size next
// to that is a guess.
const float CLOUD_UP = 0.006, CLOUD_SHADOW_UP = 0.012;
const float CLOUD_LIGHT = 0.5; // white clouds would burn out under this preview's sun
uniform vec3 air_color; // the planet's own, from its sky settings

struct Cloud { float cover, density; vec3 normal; };

float cloudCover(Hemi h, float tall, vec3 p) {
	float edges = tile_factor_clouds_edges * tile_factor_clouds_inside * 1.6;
	vec4 wide = hemiSample(noise_01_texture, h, 0.5 * edges, 0.0);
	float mid = hemiSample(noise_01_texture, h, 5.0 * edges, 0.0).g;
	float fine = hemiSample(noise_01_texture, h, 10.0 * edges, 0.0).g;
	float v = sat(tall - 0.3 * (wide.r + wide.g) + 0.3 * mid + 0.2 * fine);
	float gap = 1.0 - cloud_amount * textureLod(noise_01_texture, globeUV(p) * 2.0, 0.0).r;
	return sat((v - gap) * -cloud_contrast * 10.0);
}

// The clouds over a place, seen or lit along dir.
Cloud cloudAt(Spot q, vec3 dir, float up, float slant) {
	float inside = tile_factor_clouds_inside * 1.6;
	vec3 shift = (dir - q.p * dot(q.p, dir)) / slant * up;
	Spot s = Spot(normalize(q.p + shift), q.dx, q.dy);
	Hemi h = hemiOf(s);
	vec4 m = hemiSample(cloud_mask, h, inside, 0.0);
	Cloud c;
	c.cover = cloudCover(h, m.z, s.p);
	c.density = m.w;
	vec2 t = m.xy * 2.0 - 1.0;
	vec3 p = s.p;
	c.normal = normalize((vec3(1, 0, 0) - p * p.x) * t.x + (vec3(0, 1, 0) - p * p.y) * t.y
		+ p * sqrt(max(1.0 - dot(t, t), 0.0)));
	return c;
}

vec3 planetFromSpace(Spot q, vec3 view, vec3 sun) {
	vec3 p = q.p;
	vec2 uv = globeUV(p), gx = globeStep(uv, p + q.dx), gy = globeStep(uv, p + q.dy);
	Ground g = groundAt(q, uv, gx, gy);
	float ndv = dot(p, view), ndg = dot(p, sun);
	Cloud over = cloudAt(q, view, CLOUD_UP * sat((ndv - 0.05) * 10.0), max(ndv, 0.05));

	vec3 col = vec3(0);
	if (over.cover < 1.0) {
		float shade = 1.0 - cloudAt(q, sun, CLOUD_SHADOW_UP, sat(ndg * 0.5 + 0.5) + 0.05).cover;
		shade = (shade * shade * 0.9 + 0.1) * sat((ndg + 0.1) * 10.0);
		float ndl = sat(dot(g.normal, sun));
		col = g.color * (ndl * shade * sun_strength * g.occlusion + ambient);
		float gloss = pow(sat(dot(g.normal, normalize(sun + view))), 40.0) * 0.04 * (1.0 + 3.0 * (1.0 - g.solid));
		col += 0.6 * gloss * ndl * shade * sun_strength;
		// Its lights always burn, but by day the sun outshines them.
		float shore = max(min(g.solid * 100.0, 1.0) - max(g.solid - 0.2, 0.0) * 10.0, 0.0);
		vec3 lights = emissive_color * emissive_intensity;
		lights *= g.glow / (1.0 + 0.7 * max(lights.r, max(lights.g, lights.b))); // keeps their hue
		col += lights * (1.0 - shore) * (1.0 - over.cover) * (1.0 - smoothstep(0.0, 0.25, ndg));
	}
	// Haze lies in the low places.
	vec3 air = air_color * 0.15 * sat((ndg + 0.1) * 2.0) * 2.0 * PI * sun_strength;
	col = mix(col, air / PI * fog_color_hax * 2.0, sat((1.0 - g.height - fog_height) * fog_intesity * 1.65));

	if (over.cover > 0.0) {
		float lit = sat((ndg + 0.12725) * 4.0), thin = over.cover * (over.density - 1.0);
		float thick = sat(thin + 1.0), body = sat(thin + 0.42);
		float d = dot(over.normal, sun), wrap = abs(d) * 0.5 + 0.5;
		wrap = mix(wrap, 1.0, body * 0.4);
		vec3 c = cloud_color * sat(d) * lit * thick;
		c += pow(air_color, vec3(2.0 - thick * wrap)) * wrap * 0.8 * body * (1.0 - 0.4 * body) * thick * lit;
		c = c * sun_strength * CLOUD_LIGHT + cloud_color * (ambient + air / PI * CLOUD_LIGHT) * thick;
		c += air_color * cloud_color * 0.02 * (1.0 + sat((-ndg - 0.15) * 4.0) * vec3(0.0, 0.65, 0.5));
		col = mix(col, c, over.cover);
	}
	float fres = pow(1.0 - sat(ndv), 5.0);
	return col + sat((fres - 0.05) * (ndg + 0.4663)) * air_color * sun_strength * 0.5;
}
