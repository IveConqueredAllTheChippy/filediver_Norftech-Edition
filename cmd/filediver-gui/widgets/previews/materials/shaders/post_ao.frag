#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Ambient occlusion from the depth buffer (FORK.md 89), at half size. For each pixel,
// points on a spiral around it are rebuilt in view space; points in front of the surface
// (along its normal) and close to it darken it.
in vec2 screenUV;
out vec4 fragColor;

uniform sampler2D depthMap;
uniform mat4 projection;
uniform float radius;   // scene units
uniform float strength;
uniform vec2 texel;     // of the depth map

#include "post_common.glsl"

const int SAMPLES = 12;
const float TAU = 6.28318530718;

void main() {
    float d = texture(depthMap, screenUV).r;
    if (d >= 1.0) {
        fragColor = vec4(1.0);
        return;
    }
    vec3 p = viewPos(screenUV, d, projection);
    vec3 n = normalize(cross(dFdx(p), dFdy(p)));
    if (dot(n, p) > 0.0) {
        n = -n;
    }
    // Radius on screen: projection scale of radius at this depth, in uv units.
    float screenR = radius * projection[1][1] / -p.z * 0.5;
    if (screenR < texel.y * 1.5) {
        fragColor = vec4(1.0); // smaller than a pixel: nothing to see
        return;
    }
    screenR = min(screenR, 0.25);
    float noise = fract(sin(dot(gl_FragCoord.xy, vec2(12.9898, 78.233))) * 43758.5453);
    float occ = 0.0;
    for (int i = 0; i < SAMPLES; i++) {
        float t = (float(i) + 0.5) / float(SAMPLES);
        float a = (float(i) * 2.399963 + noise * TAU); // golden angle spiral, turned per pixel
        vec2 offs = vec2(cos(a), sin(a)) * screenR * sqrt(t);
        vec2 uv = screenUV + offs * vec2(texel.x / texel.y, 1.0);
        float sd = texture(depthMap, uv).r;
        if (sd >= 1.0) {
            continue;
        }
        vec3 v = viewPos(uv, sd, projection) - p;
        float vv = dot(v, v);
        float vl = sqrt(vv);
        if (vl < 0.02 * radius) {
            continue; // the same surface: depth noise, not a crease
        }
        // cosine between the normal and the direction to the sample, fading with distance
        float falloff = max(0.0, 1.0 - vv / (radius * radius));
        occ += max(0.0, dot(v, n) / vl - 0.1) * falloff;
    }
    float ao = 1.0 - strength * 2.0 * occ / float(SAMPLES);
    fragColor = vec4(clamp(ao, 0.0, 1.0));
}
