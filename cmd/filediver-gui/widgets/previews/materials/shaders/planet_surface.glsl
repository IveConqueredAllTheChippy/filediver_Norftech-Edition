// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The Helldivers 2 ship hologram planet, drawn from the game's own textures and settings.
// Shared by the Planets window and the unit preview. The surface follows the game's mission_planet_hologram shader (as read from the
// 2024-02-08 build); lighting strength, line widths and city marks are this program's choice.
const float PI = 3.14159265358979;

uniform sampler2D noise_01_texture;
uniform sampler2D basemap_highlands;   // normal xy, colour position in the strip, occlusion
uniform sampler2D basemap_lowlands;
uniform sampler2D heightmap_highlands;
uniform sampler2D heightmap_lowlands;
uniform sampler2D continents_LUT;      // the colour strip
uniform sampler2D emissive_planet;
uniform sampler2D hologram_pattern;
uniform sampler2D continents;          // r: lowland, g: land height and ice

uniform float tile_factor, tile_factor_noise, displace_uvs, emissive_planet_tiling;
uniform float color_variation_highland, color_variation_lowland;
uniform float river_amount, river_smooth, civilization_amount, emissive_intensity;
uniform vec3 color_tint, deep_water_color, shallow_water_color, emissive_color;

uniform vec3 atmosphere;      // rim and grid colour, linear
uniform float sun_strength;
uniform float ambient;
uniform float relief;

float sat(float x) { return clamp(x, 0.0, 1.0); }
vec3 sat(vec3 x) { return clamp(x, 0.0, 1.0); }

// A place on the globe with its change to the next pixel right and up.
struct Spot { vec3 p, dx, dy; };

Spot spotOf(vec3 p) {
	Spot s;
	s.p = normalize(p);
	s.dx = dFdx(p) / length(p); // the planet models are not 1 in size
	s.dy = dFdy(p) / length(p);
	// Across a cut of a flat map neighbouring pixels are far apart on the globe.
	if (dot(s.dx, s.dx) > 0.02 || dot(s.dy, s.dy) > 0.02) { s.dx = vec3(0); s.dy = vec3(0); }
	return s;
}

// The surface is mapped with one round picture per hemisphere.
vec2 southUV(vec3 p) { return p.xy / (length(vec3(p.xy, 1.0 - p.z)) + 1e-6); }
float north_shift = 4.2235; // the hologram reads its northern half elsewhere in the pictures than the real planet
vec2 northUV(vec3 p) { return p.xy / (length(vec3(p.xy, 1.0 + p.z)) + 1e-6) + north_shift; }

struct Hemi { vec2 s, sx, sy, n, nx, ny; float north; };

Hemi hemiOf(Spot q) {
	Hemi h;
	h.s = southUV(q.p); h.sx = southUV(q.p + q.dx) - h.s; h.sy = southUV(q.p + q.dy) - h.s;
	h.n = northUV(q.p); h.nx = northUV(q.p + q.dx) - h.n; h.ny = northUV(q.p + q.dy) - h.n;
	h.north = 1.0 - sat(acos(clamp(q.p.z, -1.0, 1.0)) / PI * 65.0 - 32.5);
	return h;
}

vec4 hemiSample(sampler2D t, Hemi h, float tile, float offset) {
	vec4 a = vec4(0), b = vec4(0);
	if (h.north < 1.0) a = textureGrad(t, h.s * tile + offset, h.sx * tile, h.sy * tile);
	if (h.north > 0.0) b = textureGrad(t, h.n * tile + offset, h.nx * tile, h.ny * tile);
	return mix(a, b, h.north);
}

vec2 globeUV(vec3 p) {
	return vec2(atan(p.y, p.x) / (2.0 * PI) + 0.5, acos(clamp(p.z, -1.0, 1.0)) / PI);
}

vec2 globeStep(vec2 uv, vec3 p) { // step to a neighbour, across the date line if needed
	vec2 d = globeUV(p) - uv;
	d.x -= round(d.x);
	return d;
}

vec4 globeSample(sampler2D t, vec2 uv, vec2 gx, vec2 gy) {
	// The size is picked here: textureGrad may do it for four pixels at once, which leaves a
	// line where the date line runs between them.
	vec2 size = vec2(textureSize(t, 0));
	float a = length(gx * size), b = length(gy * size);
	float lod = log2(max(max(min(a, b), max(a, b) / 8.0), 1e-6));
	float edge = 0.5 / size.y;
	return textureLod(t, vec2(uv.x, clamp(uv.y, edge, 1.0 - edge)), max(lod, 0.0));
}

float soft(float c, float n) {
	return n < 0.5 ? 2.0 * c * n + c * c * (1.0 - 2.0 * n) : sqrt(max(c, 0.0)) * (2.0 * n - 1.0) + 2.0 * c * (1.0 - n);
}

vec3 strip(float c) { return textureLod(continents_LUT, vec2(clamp(c, 0.002, 0.998)), 0.0).rgb; }

vec3 overlay(vec3 c, vec3 t) {
	return mix(1.0 - 2.0 * (1.0 - c) * (1.0 - t), 2.0 * t * c, lessThan(c, vec3(0.5)));
}

float gridLines(vec2 uv, vec2 gx, vec2 gy) {
	// The pattern's lines are thinner than its smaller sizes can hold, so it is read at
	// full size, several times per pixel.
	float g = 0.0;
	const int N = 3;
	for (int y = 0; y < N; y++)
		for (int x = 0; x < N; x++) {
			vec2 o = (vec2(x, y) + 0.5) / float(N) - 0.5;
			g += sat((textureLod(hologram_pattern, (uv + gx * o.x + gy * o.y) * 50.0, 0.0).r - 0.94) * 20.0);
		}
	return g / float(N * N);
}

// The ground without light.
struct Ground {
	vec3 color;  // linear
	vec3 normal;
	float glow;  // of cities, lava and the like
	vec3 lights; // that in colour
	float land, solid, occlusion; // solid: neither sea nor river
	float coast;
	float height; // 0 on the sea
};

Ground groundAt(Spot q, vec2 uv, vec2 gx, vec2 gy) {
	vec3 p = q.p;
	Hemi h = hemiOf(q);
	Ground g;

	vec4 n = hemiSample(noise_01_texture, h, tile_factor_noise, 0.0);
	vec2 ct = globeSample(continents, uv, gx, gy).rg;
	float R = ct.r, G = ct.g;
	float water = sat((sat(1.0 - soft(G, 0.718 * n.g)) - 0.51) * 100.0), land = 1.0 - water;
	float low = sat(1.0 - R), highlow = sat((low - 0.1) * 1.6);

	vec4 hi = hemiSample(basemap_highlands, h, tile_factor, displace_uvs);
	vec4 lo = hemiSample(basemap_lowlands, h, tile_factor, displace_uvs);
	float snow = max(land - sat((G - 0.43) * 10.0), 0.0);
	float varHigh = max(soft(color_variation_highland, n.g) - snow, 0.0);
	float varLow = max(soft(color_variation_lowland, n.g) - snow, 0.0);
	float height = mix(hemiSample(heightmap_highlands, h, tile_factor, displace_uvs).r,
		hemiSample(heightmap_lowlands, h, tile_factor, displace_uvs).r, highlow);

	vec3 c = mix(strip(1.0 - hi.b * varHigh), strip(1.0 - lo.b * varLow), low);
	c = mix(1.0 - 2.0 * (1.0 - c) * (1.0 - c), 2.0 * c * c, lessThan(c, vec3(0.5)));
	c = sat(overlay(c, color_tint));

	float r = 1.0 - river_amount;
	float river = sat(river_smooth * 200.0 * ((1.0 - height * land) - r));
	float L = max(land - river, 0.0);
	vec2 nt = mix(hi.rg * 2.0 - 1.0, lo.rg * 2.0 - 1.0, highlow) * L * relief * (1.0 - sat(snow));
	g.normal = normalize(p + (vec3(1, 0, 0) - p * p.x) * nt.x + (vec3(0, 1, 0) - p * p.y) * nt.y);

	vec3 w = mix(deep_water_color, shallow_water_color, sat((height * land - r) * 10.0));
	w *= clamp(height * 1.2, 0.0, 0.5);
	g.color = mix(w, c, L);
	g.land = land;
	g.height = height * land;
	g.solid = L;
	g.occlusion = mix(hi.a, lo.a, low);
	g.coast = max(water * land, 0.5 * sat(fwidth(water)));
	g.glow = sat(hemiSample(emissive_planet, h, emissive_planet_tiling, 0.0).r * L * lo.a
		* sat(n.r - 0.25) * 6.0 - (1.0 - min(civilization_amount, 0.9)));
	g.lights = min(emissive_color * emissive_intensity, vec3(6.0)) * g.glow;
	return g;
}

// Colour of the surface, linear. view and sun point away from the globe.
// hologram: with its coast lines and grid, and lights that also burn by day.
vec3 planetSurface(Spot q, vec3 view, vec3 sun, bool flat_map, bool hologram) {
	vec3 p = q.p;
	vec2 uv = globeUV(p), gx = globeStep(uv, p + q.dx), gy = globeStep(uv, p + q.dy);
	Ground g = groundAt(q, uv, gx, gy);

	float fres = pow(1.0 - sat(dot(p, view)), 5.0);
	float ndl = sat(dot(g.normal, sun)), ndg = dot(p, sun);
	vec3 col = g.color * (ndl * sun_strength * g.occlusion + ambient);
	if (!flat_map) {
		float spec = pow(sat(dot(g.normal, normalize(sun + view))), 40.0) * 0.04 * (1.0 + 3.0 * (1.0 - g.solid));
		col += 0.6 * spec * ndl * sun_strength;
	}
	col += hologram ? g.lights : g.lights * (1.0 - smoothstep(0.0, 0.25, ndg));

	if (hologram) {
		float line = g.coast;
		if (!flat_map) line += fres * gridLines(uv, gx, gy);
		col = mix(col, atmosphere, 0.05);
		col = mix(col, atmosphere * 1.2, sat(2.0 * line));
	}
	return col + sat((fres - 0.05) * (ndg + 0.4663)) * atmosphere * sun_strength * 0.5;
}
