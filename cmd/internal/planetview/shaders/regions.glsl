// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Regions and cities over a planet's surface; needs planet_surface.glsl before it.
// Regions
uniform sampler2D cells;      // cellTable in planetdata.go
uniform usampler2D cell_guess;
uniform vec3 mark_color;      // linear
uniform bool show_regions, show_cities, show_graticule;
uniform int marked_cell;      // under the mouse, or -1
uniform int picked_city;      // or -1
uniform float line_scale;
uniform bool signs;           // cities have signs and blocks of their own

vec4 cellRow(int cell, int row) { return texelFetch(cells, ivec2(cell, row), 0); }

int cellAt(vec3 p) {
	ivec2 size = textureSize(cell_guess, 0);
	int cell = int(texelFetch(cell_guess, clamp(ivec2(globeUV(p) * vec2(size)), ivec2(0), size - 1), 0).r);
	int rows = textureSize(cells, 0).y;
	for (int k = 0; k < 2; k++) {
		int best = cell;
		float d = dot(p, cellRow(cell, 0).xyz);
		for (int r = 2; r < rows; r++) {
			vec4 o = cellRow(cell, r);
			if (o.w < 0.0) break;
			float e = dot(p, o.xyz);
			if (e > d) { d = e; best = int(o.w); }
		}
		cell = best;
	}
	return cell;
}

float lineCover(float dist, float half_width, float pixel) {
	return 1.0 - smoothstep(max(half_width - 0.5 * pixel, 0.0), half_width + 0.5 * pixel, dist);
}

// Region borders, city areas and city squares over the surface. Fills are mixed in light,
// lines on the finished picture. Returns the screen colour.
vec3 withRegions(vec3 surface, Spot q) {
	float pixel = max(length(q.dx), length(q.dy));
	vec3 line_color = pow(sat(mark_color), vec3(1.0 / 2.2));
	if (show_graticule) {
		float lat = asin(clamp(q.p.z, -1.0, 1.0)), lon = atan(q.p.y, q.p.x), every = PI / 12.0;
		float a = abs(lat - round(lat / every) * every);
		float b = abs(lon - round(lon / every) * every) * cos(lat);
		if (abs(lat) > 1.3) b = abs(lon - round(lon / (every * 6.0)) * every * 6.0) * cos(lat);
		// A pixel's size along each line's own direction, so lines keep their width where a flat
		// map stretches the globe.
		vec3 east = normalize(vec3(-q.p.y, q.p.x, 1e-9)), north = cross(q.p, east);
		float up = length(vec2(dot(north, q.dx), dot(north, q.dy))), along = length(vec2(dot(east, q.dx), dot(east, q.dy)));
		surface = mix(surface, vec3(0.8), 0.35 * max(lineCover(a, 0.6 * up, up), lineCover(b, 0.6 * along, along)));
	}
	if (!show_regions && !show_cities) return toScreen(surface);

	vec3 p = q.p;
	int own = cellAt(p);
	vec4 site = cellRow(own, 0), mid = cellRow(own, 1);
	int city = show_cities ? int(mid.w) : -1;
	float thin = 9.0, strong = 9.0;
	int rows = textureSize(cells, 0).y;
	for (int r = 2; r < rows; r++) {
		vec4 o = cellRow(own, r);
		if (o.w < 0.0) break;
		vec3 across = site.xyz - o.xyz;
		float d = dot(p, across) / length(across);
		int other = show_cities ? int(cellRow(int(o.w), 1).w) : -1;
		bool blocked = int(site.w) == 2 && int(cellRow(int(o.w), 0).w) == 2;
		if (other != city) strong = min(strong, d);
		else if (!blocked) thin = min(thin, d);
	}
	if (city >= 0) surface = mix(surface, mark_color, city == picked_city ? 0.4 : (signs ? 0.1 : 0.2));
	if (own == marked_cell) surface = mix(surface, vec3(1.0), 0.12);
	vec3 col = toScreen(surface);

	if (show_regions) {
		col = mix(col, line_color, 0.12 * exp(-thin / 0.004));
		col = mix(col, line_color, 0.41 * lineCover(thin, max(min(0.00225, 1.6 * pixel) * line_scale, 0.5 * pixel), pixel));
	}
	if (show_cities) {
		float mark = signs && city != picked_city ? 0.45 : 1.0;
		col = mix(col, line_color, mark * 0.35 * exp(-strong / 0.006));
		col = mix(col, line_color, mark * 0.96 * lineCover(strong, max(min(0.0057, 4.0 * pixel) * line_scale, 0.7 * pixel), pixel));
		if (city >= 0 && !signs) {
			// The city square: find the middle of the city this region belongs to.
			for (int r = 1; r < rows; r++) {
				int c = r == 1 ? own : int(cellRow(own, r).w);
				if (c < 0) break;
				if (int(cellRow(c, 0).w) != 3 || int(cellRow(c, 1).w) != city) continue;
				vec3 m = cellRow(c, 1).xyz;
				vec3 ex = normalize(cross(vec3(0, 0, 1), m)), ey = cross(m, ex);
				vec2 a = abs(vec2(dot(p, ex), dot(p, ey)));
				float d = max(a.x, a.y) - 0.034;
				col = mix(col, line_color, 0.43 * (1.0 - smoothstep(-0.5 * pixel, 0.5 * pixel, d)));
				col = mix(col, vec3(1), lineCover(abs(d), max(min(0.0023, 1.5 * pixel) * line_scale, 0.6 * pixel), pixel));
				break;
			}
		}
	}
	return col;
}
