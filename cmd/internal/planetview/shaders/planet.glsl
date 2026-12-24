// The Helldivers 2 ship hologram planet, drawn from the game's own textures and settings.
// The surface follows the game's mission_planet_hologram shader (as read from the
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

// Regions
uniform sampler2D cells;      // cellTable in planetdata.go
uniform usampler2D cell_guess;
uniform vec3 mark_color;      // linear
uniform bool show_regions, show_cities, show_graticule;
uniform int marked_cell;      // under the mouse, or -1
uniform int picked_city;      // or -1
uniform float line_scale;

float sat(float x) { return clamp(x, 0.0, 1.0); }
vec3 sat(vec3 x) { return clamp(x, 0.0, 1.0); }

// A place on the globe with its change to the next pixel right and up.
struct Spot { vec3 p, dx, dy; };

Spot spotOf(vec3 p) {
	Spot s;
	s.p = normalize(p);
	s.dx = dFdx(p);
	s.dy = dFdy(p);
	// Across a cut of a flat map neighbouring pixels are far apart on the globe.
	if (dot(s.dx, s.dx) > 0.02 || dot(s.dy, s.dy) > 0.02) { s.dx = vec3(0); s.dy = vec3(0); }
	return s;
}

// The surface is mapped with one round picture per hemisphere.
vec2 southUV(vec3 p) { return p.xy / (length(vec3(p.xy, 1.0 - p.z)) + 1e-6); }
vec2 northUV(vec3 p) { return p.xy / (length(vec3(p.xy, 1.0 + p.z)) + 1e-6) + 4.2235; }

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

// Colour of the surface, linear. view and sun point away from the globe.
vec3 planetSurface(Spot q, vec3 view, vec3 sun, bool flat_map) {
	vec3 p = q.p;
	Hemi h = hemiOf(q);
	vec2 uv = globeUV(p), gx = globeStep(uv, p + q.dx), gy = globeStep(uv, p + q.dy);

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
	float ao = mix(hi.a, lo.a, low);

	vec2 nt = mix(hi.rg * 2.0 - 1.0, lo.rg * 2.0 - 1.0, highlow) * L * relief * (1.0 - sat(snow));
	vec3 N = normalize(p + (vec3(1, 0, 0) - p * p.x) * nt.x + (vec3(0, 1, 0) - p * p.y) * nt.y);

	vec3 w = mix(deep_water_color, shallow_water_color, sat((height * land - r) * 10.0));
	w *= clamp(height * 1.2, 0.0, 0.5);
	vec3 base = mix(w, c, L);

	float fres = pow(1.0 - sat(dot(p, view)), 5.0);
	float ndl = sat(dot(N, sun)), ndg = dot(p, sun);
	vec3 col = base * (ndl * sun_strength * ao + ambient);
	if (!flat_map) {
		float spec = pow(sat(dot(N, normalize(sun + view))), 40.0) * 0.04 * (1.0 + 3.0 * (1.0 - L));
		col += 0.6 * spec * ndl * sun_strength;
	}
	float lights = sat(hemiSample(emissive_planet, h, emissive_planet_tiling, 0.0).r * L * lo.a
		* sat(n.r - 0.25) * 6.0 - (1.0 - min(civilization_amount, 0.9)));
	col += lights * min(emissive_color * emissive_intensity, vec3(6.0));

	float lines = water * land; // the coast
	if (!flat_map) lines += fres * gridLines(uv, gx, gy);
	col = mix(col, atmosphere, 0.05);
	col = mix(col, atmosphere * 1.2, sat(2.0 * lines));
	return col + sat((fres - 0.05) * (ndg + 0.4663)) * atmosphere * sun_strength * 0.5;
}

vec3 toScreen(vec3 c) {
	c = sat(c);
	return mix(1.055 * pow(c, vec3(1.0 / 2.4)) - 0.055, c * 12.92, lessThanEqual(c, vec3(0.0031308)));
}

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
	if (city >= 0) surface = mix(surface, mark_color, city == picked_city ? 0.45 : 0.2);
	if (own == marked_cell) surface = mix(surface, vec3(1.0), 0.12);
	vec3 col = toScreen(surface);

	if (show_regions) {
		col = mix(col, line_color, 0.12 * exp(-thin / 0.004));
		col = mix(col, line_color, 0.41 * lineCover(thin, max(min(0.00225, 1.6 * pixel) * line_scale, 0.5 * pixel), pixel));
	}
	if (show_cities) {
		col = mix(col, line_color, 0.35 * exp(-strong / 0.006));
		col = mix(col, line_color, 0.96 * lineCover(strong, max(min(0.0057, 4.0 * pixel) * line_scale, 0.7 * pixel), pixel));
		if (city >= 0) {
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
