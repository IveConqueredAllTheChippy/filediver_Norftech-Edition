#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Decals of the first Helldivers game (FORK.md 254): a box that lays its picture along its
// y axis on everything inside of it. Drawn once per pixel, after the solid scene.

#include "studio_lights.glsl"

out vec4 fragColor;

in vec3 objPosition;
in mat4 instanceModel;

uniform mat4 projection;
uniform mat4 view;
uniform mat4 model;
uniform vec3 viewPosition;

uniform sampler2D diffuse_map;
uniform sampler2D sceneDepth;
uniform vec3 boxMin;
uniform vec3 boxMax;
uniform vec2 uv_offset;
uniform vec2 uv_scale;
uniform float alpha;

const mat4 glToStingray = mat4(
    1, 0, 0, 0,
    0, 0, -1, 0,
    0, 1, 0, 0,
    0, 0, 0, 1
);

void main() {
    mat4 place = model * glToStingray * instanceModel;
    mat4 toBox = inverse(place);
    vec3 size = max(boxMax - boxMin, vec3(0.0001));

    // Of the box's faces only the ones that point away from the camera draw: there is one
    // for every pixel of the box, also with the camera inside.
    vec3 eye = (toBox * vec4(viewPosition, 1.0)).xyz;
    vec3 side = (objPosition - (boxMin + boxMax) * 0.5) / size;
    vec3 a = abs(side);
    vec3 normal = a.x >= max(a.y, a.z) ? vec3(sign(side.x), 0.0, 0.0)
        : a.y >= a.z ? vec3(0.0, sign(side.y), 0.0) : vec3(0.0, 0.0, sign(side.z));

    // what the scene shows here
    vec2 screen = gl_FragCoord.xy / vec2(textureSize(sceneDepth, 0));
    float depth = texelFetch(sceneDepth, ivec2(gl_FragCoord.xy), 0).r;
    vec4 seen = inverse(projection) * vec4(vec3(screen, depth) * 2.0 - 1.0, 1.0);
    vec3 world = (inverse(view) * vec4(seen.xyz / seen.w, 1.0)).xyz;
    vec3 p = (toBox * vec4(world, 1.0)).xyz;

    vec2 uv = vec2(0.5 + p.x / size.x, 0.5 - p.z / size.z) * uv_scale + uv_offset;
    vec4 color = texture(diffuse_map, uv);
    vec3 up = normalize(cross(dFdx(world), dFdy(world)) + vec3(0.0, 0.000001, 0.0));

    if (dot(normal, objPosition - eye) <= 0.0 || depth >= 1.0 || any(lessThan(p, boxMin)) || any(greaterThan(p, boxMax))) {
        discard;
    }
    // lit about as calculateLighting does for a rough surface
    float light = 0.35 + 0.75 * max(dot(up, key_dir), 0.0) + 0.25 * max(dot(up, fill_dir), 0.0) + 0.2 * max(up.y, 0.0);
    float opacity = clamp(color.a * alpha, 0.0, 1.0);
    // brighter than in the file, as in hd1.frag
    fragColor = vec4(pow(clamp(color.rgb, 0.0, 1.0), vec3(0.65)) * light * opacity, opacity);
}
