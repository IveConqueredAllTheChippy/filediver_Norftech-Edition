#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Planet models (FORK.md 222, planet_material.go): the big planets, as a hologram and as seen
// from space, and the small balls of the galaxy map. The recipes are shared with the Planets
// window. The light hangs above the viewer's left shoulder and moves along with the camera.
#define continents continents_texture_map // the slot's name
#include "planet_surface.glsl"
#include "planet_space.glsl"
#include "planet_ball.glsl"
#include "screencolor.glsl"

in vec3 objPosition;
in mat4 instanceModel;
out vec4 fragColor;

uniform vec3 viewPosition;
uniform mat4 model;
uniform bool planet_ball;
uniform bool planet_lines;
uniform bool planet_glow;
uniform vec3 glow_tint;
uniform vec4 ball_look[9];
uniform vec4 ball_state; // effect, destruction, hide
uniform sampler2D texture_map;
uniform sampler2D bh_noise;

void main() {
	// object.vert's instanceModel turns the axes another way than the picture itself does.
	const mat4 OBJECT_VERT_AXES = mat4(1, 0, 0, 0, 0, 0, 1, 0, 0, -1, 0, 0, 0, 0, 0, 1);
	mat4 world = model * transpose(OBJECT_VERT_AXES) * instanceModel;
	mat3 to_planet = inverse(mat3(world));
	vec3 out_view = normalize(viewPosition - vec3(world * vec4(objPosition, 1.0)));
	vec3 right = normalize(cross(vec3(0, 1, 0), out_view) + vec3(1e-5, 0, 0));
	vec3 light = normalize(out_view + cross(out_view, right) * 0.7 - right * 0.9);
	vec3 view = normalize(to_planet * out_view), sun = normalize(to_planet * light);
	if (planet_glow) { // brightest just outside the planet, premultiplied for the see-through pass
		float across = abs(dot(normalize(objPosition), view));
		float a = smoothstep(0.0, 0.36, across) * pow(1.0 - across, 3.0);
		fragColor = vec4(toScreen(glow_tint) * a, a * 0.35);
		return;
	}
	if (!planet_ball) {
		Spot q = spotOf(objPosition);
		vec3 c = vec3(0);
		if (planet_lines) {
			c = planetSurface(q, view, sun, false, true);
		} else { // its pictures repeat many times over, so several places a pixel
			north_shift = 0.0;
			for (int i = 0; i < 4; i++) {
				vec2 o = vec2(i % 2, i / 2) - 0.5;
				o = vec2(o.x - 0.5 * o.y, o.y + 0.5 * o.x) * 0.8;
				c += planetFromSpace(Spot(normalize(q.p + q.dx * o.x + q.dy * o.y), q.dx * 0.5, q.dy * 0.5), view, sun) / 4.0;
			}
		}
		fragColor = vec4(toScreen(c), 1.0);
		return;
	}
	BallLook s = BallLook(ball_look[0], ball_look[1], ball_look[2], ball_look[3], ball_look[4],
		ball_look[5], ball_look[6], ball_look[7], ball_look[8]);
	vec3 n = normalize(objPosition), p = TO_BALL * n;
	vec2 uv = ballUV(p), gx = dFdx(uv), gy = dFdy(uv);
	gx.x -= round(gx.x); gy.x -= round(gy.x);
	vec4 c = ballColor(s, texture_map, bh_noise, uv, gx, gy, n, view, sun, 0.0, int(ball_state.x), ball_state.y, ball_state.z, 0.0);
	if (c.a < 0.5) discard;
	fragColor = vec4(toScreen(c.rgb), 1.0);
}
