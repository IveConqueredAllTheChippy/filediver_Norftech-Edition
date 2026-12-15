#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Blurs the half-size AO (FORK.md 89), 4x4 taps, skipping taps across depth edges.
in vec2 screenUV;
out vec4 fragColor;

uniform sampler2D aoMap;
uniform sampler2D depthMap;
uniform mat4 projection;
uniform vec2 texel; // of the AO map

#include "post_common.glsl"

void main() {
    float d0 = texture(depthMap, screenUV).r;
    float z0 = viewPos(screenUV, d0, projection).z;
    float sum = 0.0;
    float wsum = 0.0;
    for (int y = -2; y < 2; y++) {
        for (int x = -2; x < 2; x++) {
            vec2 uv = screenUV + (vec2(x, y) + 0.5) * texel;
            float z = viewPos(uv, texture(depthMap, uv).r, projection).z;
            float w = 1.0 / (0.0001 + abs(z - z0) / max(abs(z0), 0.0001) * 40.0 + 0.0);
            w = min(w, 1.0);
            sum += texture(aoMap, uv).r * w;
            wsum += w;
        }
    }
    fragColor = vec4(wsum > 0.0 ? sum / wsum : 1.0);
}
