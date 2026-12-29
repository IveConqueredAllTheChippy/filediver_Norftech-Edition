#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Brings the light of an effect to the screen, with a glow around what is too bright.
in vec2 fragUV;

uniform sampler2D scene;
uniform float bloom;

out vec4 outColor;

void main() {
    vec3 c = textureLod(scene, fragUV, 0.0).rgb;
    if (bloom > 0.0) {
        vec3 around = vec3(0.0);
        vec2 size = vec2(textureSize(scene, 0));
        for (int level = 2; level <= 6; level++) {
            vec2 texel = exp2(float(level)) / size;
            vec3 s = vec3(0.0);
            for (int i = 0; i < 9; i++) {
                vec2 at = fragUV + (vec2(i % 3, i / 3) - 1.0) * texel;
                // a soft tent, and no single point so bright that its square pixels show
                float weight = (2.0 - abs(float(i % 3) - 1.0)) * (2.0 - abs(float(i / 3) - 1.0));
                s += min(max(textureLod(scene, at, float(level)).rgb - 0.8, 0.0), 3.0) * weight;
            }
            around += s / 16.0;
        }
        c += around * bloom;
    }
    c = 1.0 - exp(-c * 1.35);
    outColor = vec4(pow(c, vec3(1.0 / 2.2)), 1.0);
}
