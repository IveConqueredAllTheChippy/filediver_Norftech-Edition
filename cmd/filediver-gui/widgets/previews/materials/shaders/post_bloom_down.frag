#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Bloom, one step down the size chain (FORK.md 92). 13 taps in a box pattern, weighted.
// The first step keeps only the part of each colour above the threshold (soft knee).
in vec2 screenUV;
out vec4 fragColor;

uniform sampler2D src;
uniform vec2 texel; // of src
uniform int firstPass;
uniform float threshold;

#include "post_common.glsl"

vec3 brightPart(vec3 c) {
    float l = luma(c);
    float knee = threshold * 0.5;
    float soft = clamp(l - threshold + knee, 0.0, 2.0 * knee);
    soft = soft * soft / (4.0 * knee + 0.00001);
    float contrib = max(soft, l - threshold) / max(l, 0.00001);
    return c * contrib;
}

void main() {
    vec2 t = texel;
    vec3 a = texture(src, screenUV + t * vec2(-2, -2)).rgb;
    vec3 b = texture(src, screenUV + t * vec2(0, -2)).rgb;
    vec3 c = texture(src, screenUV + t * vec2(2, -2)).rgb;
    vec3 d = texture(src, screenUV + t * vec2(-2, 0)).rgb;
    vec3 e = texture(src, screenUV).rgb;
    vec3 f = texture(src, screenUV + t * vec2(2, 0)).rgb;
    vec3 g = texture(src, screenUV + t * vec2(-2, 2)).rgb;
    vec3 h = texture(src, screenUV + t * vec2(0, 2)).rgb;
    vec3 i = texture(src, screenUV + t * vec2(2, 2)).rgb;
    vec3 j = texture(src, screenUV + t * vec2(-1, -1)).rgb;
    vec3 k = texture(src, screenUV + t * vec2(1, -1)).rgb;
    vec3 l = texture(src, screenUV + t * vec2(-1, 1)).rgb;
    vec3 m = texture(src, screenUV + t * vec2(1, 1)).rgb;
    vec3 col = e * 0.125 + (a + c + g + i) * 0.03125 + (b + d + f + h) * 0.0625 + (j + k + l + m) * 0.125;
    if (firstPass == 1) {
        col = brightPart(min(col, vec3(64.0)));
    }
    fragColor = vec4(max(col, vec3(0.0)), 1.0);
}
