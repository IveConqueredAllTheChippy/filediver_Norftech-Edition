#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The 55 sectors over the disc: filled with the colour of who fights there, thin borders.
// The game builds them as meshes, here each pixel works out its own piece.
in vec2 place;
out vec4 color;
uniform usampler2D pieces;      // sector of each ring (y) and slice (x)
uniform sampler2D background_alpha; // the dots of the fill
uniform vec4 fills[55];         // screen colour, strength
uniform int marked;             // sector under the mouse or -1
uniform float fill_strength;
uniform float border;           // half width, map units
uniform float background_tile;
uniform float side_glow;        // how strongly the edge of a side's sectors is lit

const float TAU = 6.28318530717959;
const float RINGS = 10.0, SLICES = 24.0;

int sector(int ring, int slice) {
	if (ring < 0 || ring >= int(RINGS)) return -1;
	return int(texelFetch(pieces, ivec2((slice + int(SLICES)) % int(SLICES), ring), 0).r);
}

void main() {
	float r = length(place), a = atan(place.x, place.y);
	if (a < 0.0) a += TAU;
	float fr = r * RINGS, fs = a / TAU * SLICES;
	int ring = int(fr), slice = min(int(fs), int(SLICES) - 1);
	float pixel = max(length(dFdx(place)), length(dFdy(place)));
	if (r > 1.0 + 2.0 * border + pixel) discard;
	ring = min(ring, int(RINGS) - 1);
	int own = sector(ring, slice);

	// The nearest border: only edges to another sector count. The marked one owns its border.
	float d = 9.0;
	bool lit = own == marked;
	float side = 9.0; // the nearest edge to another side
	vec3 side_color = vec3(0);
	float edges[4] = float[4](r - float(ring) / RINGS, float(ring + 1) / RINGS - r,
		sin((fs - float(slice)) / SLICES * TAU) * r, sin((float(slice + 1) - fs) / SLICES * TAU) * r);
	int others[4] = int[4](sector(ring - 1, slice), sector(ring + 1, slice), sector(ring, slice - 1), sector(ring, slice + 1));
	for (int i = 0; i < 4; i++) {
		if (i == 0 && ring == 0) continue;
		if (others[i] == own) continue;
		if (abs(edges[i]) < d) d = abs(edges[i]);
		int o = others[i];
		vec4 there = o < 0 ? vec4(0) : fills[o];
		if (distance(there, fills[own]) > 0.01 && abs(edges[i]) < side) {
			side = abs(edges[i]);
			side_color = fills[own].a > 0.0 ? fills[own].rgb : there.rgb;
		}
		if (others[i] == marked && marked >= 0 && abs(edges[i]) < 2.0 * border) lit = true;
	}

	vec4 fill = fills[own];
	if (r > 1.0) fill.a = 0.0;
	float dots = clamp(texture(background_alpha, place * background_tile * 0.5).r + 0.5, 0.0, 1.0);
	float strength = fill.a * fill_strength * dots * (own == marked ? 1.0 : 0.82);
	vec3 c = fill.rgb;

	float half_width = max(lit ? border * 1.7 : border, 0.5 * pixel);
	float line = 1.0 - smoothstep(half_width - 0.5 * pixel, half_width + 0.5 * pixel, d);
	vec4 edge = vec4(0.5, 0.6, 0.7, 0.3);
	if (lit) edge = vec4(marked >= 0 && fills[marked].a > 0.0 ? min(fills[marked].rgb * 2.0, vec3(1)) : vec3(0.7, 0.85, 1.0), 0.8);
	line *= edge.a;
	if (side_glow > 0.0 && side < 9.0) {
		float glow = max(1.0 - smoothstep(half_width * 1.6 - 0.5 * pixel, half_width * 1.6 + 0.5 * pixel, side), 0.6 * exp(-side / (border * 4.0)));
		glow *= side_glow;
		edge.rgb = mix(edge.rgb, min(side_color * 1.5 + 0.1, vec3(1)), glow / max(glow + line * (1.0 - glow), 1e-4));
		line = max(line, glow);
	}
	float alpha = line + strength * (1.0 - line);
	color = vec4(mix(c, edge.rgb, line / max(alpha, 1e-4)), alpha);
}
