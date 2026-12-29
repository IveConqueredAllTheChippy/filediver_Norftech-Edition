#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// One square per planet, turned to the camera.
layout(location = 0) in vec4 planet;  // place, radius
layout(location = 1) in vec4 state;   // look, effect, destruction, hide
layout(location = 2) in vec4 ring;    // screen colour, strength
layout(location = 3) in vec4 progress; // part of the ring that is lit, marked
uniform mat4 view_projection;
uniform vec3 eye;
uniform vec3 up;
out vec3 at;
flat out vec4 ball, ball_state, ball_ring;
flat out vec4 ball_progress;
flat out vec3 right_side, up_side;
void main() {
	vec3 center = vec3(planet.xyz);
	vec3 facing = normalize(eye - center);
	right_side = normalize(cross(up, facing));
	up_side = cross(facing, right_side);
	vec2 corner = vec2(gl_VertexID % 2, gl_VertexID / 2) * 2.0 - 1.0;
	at = center + (right_side * corner.x + up_side * corner.y) * planet.w * 1.9;
	ball = planet; ball_state = state; ball_ring = ring; ball_progress = progress;
	gl_Position = view_projection * vec4(at, 1.0);
}
