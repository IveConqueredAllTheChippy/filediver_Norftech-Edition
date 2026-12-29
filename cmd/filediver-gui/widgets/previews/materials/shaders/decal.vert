#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// The box of a projected decal (FORK.md 155, decal_material.go). The lighting works in world
// space here, so "tangent" is the world.

#include "studio_lights.glsl"

layout(location = 0) in vec3 inPosition;
layout(location = 7) in mat4 instModel;

uniform mat4 projection;
uniform mat4 view;
uniform mat4 model;
uniform vec3 viewPosition;

out vec3 fragTangentLightPosition;
out vec3 fragTangentViewPosition;
out vec3 fragTangentFragmentPosition;
out vec3 fragTangentKeyDir;
out vec3 fragTangentFillDir;
out vec3 fragTangentRimDir;
out vec3 fragTangentUpDir;
flat out mat4 worldToBox;
flat out mat4 clipToWorld;
flat out int mirrored;

void main() {
    mat4 boxToWorld = model * instModel;
    vec4 world = boxToWorld * vec4(inPosition, 1.0);
    gl_Position = projection * view * world;
    mirrored = int(determinant(boxToWorld) < 0.0);
    worldToBox = inverse(boxToWorld);
    clipToWorld = inverse(projection * view);
    fragTangentLightPosition = normalize(viewPosition) * 10000.0;
    fragTangentViewPosition = viewPosition;
    // on the box instead of the surface: the direction to the eye is the same
    fragTangentFragmentPosition = world.xyz;
    fragTangentKeyDir = key_dir;
    fragTangentFillDir = fill_dir;
    fragTangentRimDir = rim_dir;
    fragTangentUpDir = vec3(0.0, 1.0, 0.0);
}
