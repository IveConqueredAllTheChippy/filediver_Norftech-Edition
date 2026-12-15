#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Post-processing composite (FORK.md 89): AO, bloom, exposure, tone curve, colour grade
// and vignette on the float scene picture.
in vec2 screenUV;
out vec4 fragColor;

uniform sampler2D scene;
uniform sampler2D aoMap;
uniform sampler2D bloomMap;
uniform sampler2D depthMap;
uniform int useAO;
uniform int useBloom;
uniform float bloomAmount;
uniform int tonemap;     // 0 clamp, 1 filmic, 2 soft
uniform float exposure;  // stops
uniform float saturation;
uniform float contrast;
uniform float warmth;
uniform float vignette;

#include "post_common.glsl"

// Narkowicz 2015, "ACES Filmic Tone Mapping Curve" (published fit).
vec3 filmic(vec3 x) {
    x *= 0.6;
    return clamp((x * (2.51 * x + 0.03)) / (x * (2.43 * x + 0.59) + 0.14), 0.0, 1.0);
}

void main() {
    vec3 col = texture(scene, screenUV).rgb;
    bool background = texture(depthMap, screenUV).r >= 1.0;
    if (useAO == 1 && !background) {
        col *= texture(aoMap, screenUV).r;
    }
    if (useBloom == 1) {
        col += texture(bloomMap, screenUV).rgb * bloomAmount;
    }
    col *= exp2(exposure);
    if (warmth != 0.0) {
        col *= vec3(1.0 + 0.10 * warmth, 1.0, 1.0 - 0.12 * warmth);
    }
    if (tonemap == 1) {
        col = filmic(col);
    } else if (tonemap == 2) {
        float l = max(luma(col), 1e-5);
        col = col * ((l / (1.0 + l)) / l) * 1.25;
    }
    col = clamp(col, 0.0, 1.0);
    float l = luma(col);
    col = mix(vec3(l), col, saturation);
    col = (col - 0.5) * contrast + 0.5;
    if (vignette > 0.0) {
        vec2 c = screenUV - 0.5;
        col *= 1.0 - vignette * smoothstep(0.2, 0.75, dot(c, c) * 2.0);
    }
    fragColor = vec4(clamp(col, 0.0, 1.0), 1.0);
}
