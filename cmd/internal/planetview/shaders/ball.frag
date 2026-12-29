#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
in vec3 at;
flat in vec4 ball, ball_state, ball_ring;
flat in vec4 ball_progress;
flat in vec3 right_side, up_side;
out vec4 color;

uniform vec3 eye;
uniform vec3 side_colors[5];
uniform float time;
uniform float brightness;
uniform sampler2D common_picture, superearth_picture, noise_picture;

#include "screencolor.glsl"
#include "ball.glsl"

layout(std430, binding = 0) readonly buffer Looks { BallLook looks[]; };

const float PI = 3.14159265358979;
// The ball's axis leans by 45 degrees, as in the game.
const mat3 TO_BALL = mat3(1, 0, 0, 0, 0.7071, -0.7071, 0, 0.7071, 0.7071);

vec2 ballUV(vec3 p) { return vec2(atan(p.y, p.x) / (2.0 * PI) + 0.5, acos(clamp(p.z, -1.0, 1.0)) / PI); }

void main() {
	vec3 center = ball.xyz;
	vec3 dir = normalize(at - eye), from = (eye - center) / ball.w;
	float b = dot(from, dir);
	float miss = length(from - b * dir), pixel = max(fwidth(miss), 1e-5);
	vec3 n = normalize(from + dir * (-b - sqrt(max(1.0 - miss * miss, 0.0))));

	int look = int(ball_state.x);
	vec3 p = TO_BALL * n;
	vec2 uv = ballUV(p);
	vec2 gx = dFdx(uv), gy = dFdy(uv);
	gx.x -= round(gx.x); gy.x -= round(gy.x);
	gx = clamp(gx, -0.2, 0.2); gy = clamp(gy, -0.2, 0.2);
	// Light comes from the middle of the galaxy, raised by half.
	vec3 sun = normalize(vec3(length(center.xy) > 1e-4 ? -normalize(center.xy) : vec2(0), 0.5));
	vec4 c;
	float seed = dot(center.xy, vec2(37.0, 91.0));
	if (looks[look].more.w > 0.5)
		c = ballColor(looks[look], superearth_picture, noise_picture, uv, gx, gy, n, -dir, sun, time, int(ball_state.y), ball_state.z, ball_state.w, seed);
	else
		c = ballColor(looks[look], common_picture, noise_picture, uv, gx, gy, n, -dir, sun, time, int(ball_state.y), ball_state.z, ball_state.w, seed);
	float cover = (1.0 - smoothstep(1.0 - pixel, 1.0, miss)) * c.a;
	color = vec4(toScreen(c.rgb * brightness) * cover, cover);

	// Our own addition: a ring in the holder's colour, filled as far as the fight is.
	vec3 off = at - center;
	vec2 q = vec2(dot(off, right_side), dot(off, up_side)) / ball.w;
	float r = length(q), mid = ball_progress.y > 0.5 ? 1.5 : 1.38, wide = max(ball_progress.y > 0.5 ? 0.11 : 0.06, 0.6 * pixel);
	float line = 1.0 - smoothstep(wide - 0.5 * pixel, wide + 0.5 * pixel, abs(r - mid));
	float turn = atan(q.x, q.y) / (2.0 * PI);
	if (turn < 0.0) turn += 1.0;
	line *= ball_ring.a;
	vec3 ring = turn <= ball_progress.x ? ball_ring.rgb : side_colors[int(ball_progress.z)];
	color += vec4(ring * line, line) * (1.0 - color.a);
	if (color.a < 0.004) discard;
}
