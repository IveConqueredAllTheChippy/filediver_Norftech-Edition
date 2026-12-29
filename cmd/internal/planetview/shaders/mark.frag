#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
in vec2 at;
out vec4 result;
uniform sampler2D picture;
uniform int kind; // markKind in marks.go
uniform vec4 color, back;
uniform vec4 part;
uniform float value, aspect;

void main() {
	vec4 c = color;
	float r = length(at * 2.0 - 1.0), pixel = max(fwidth(r), 1e-5);
	if (kind == 0) {
		vec2 uv = mix(part.xy, part.zw, at);
		c *= texture(picture, vec2(uv.x, 1.0 - uv.y));
	} else if (kind == 1) {
		c.a *= smoothstep(value - pixel, value, r) * (1.0 - smoothstep(1.0 - pixel, 1.0, r));
	} else if (kind == 2) {
		c.a *= 1.0 - smoothstep(1.0 - pixel, 1.0, r);
	} else if (kind == 4) {
		// A frame around the two parts.
		vec2 d = min(at, 1.0 - at) * vec2(aspect, 1.0);
		float edge = min(d.x, d.y);
		if (edge < 0.12) c = color;
		else if (edge < 0.26) c = vec4(0.03, 0.04, 0.05, 1.0);
		else c = at.x < value ? color : back;
	}
	if (c.a < 0.003) discard;
	result = vec4(c.rgb * c.a, c.a);
}
