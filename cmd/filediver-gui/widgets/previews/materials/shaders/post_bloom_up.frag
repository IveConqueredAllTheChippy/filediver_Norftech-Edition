#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Bloom, one step back up (FORK.md 92): 3x3 tent filter, added onto the bigger level.
in vec2 screenUV;
out vec4 fragColor;

uniform sampler2D src;
uniform vec2 texel; // of src

void main() {
    vec2 t = texel;
    vec3 col = texture(src, screenUV).rgb * 4.0;
    col += (texture(src, screenUV + vec2(t.x, 0)).rgb + texture(src, screenUV - vec2(t.x, 0)).rgb +
            texture(src, screenUV + vec2(0, t.y)).rgb + texture(src, screenUV - vec2(0, t.y)).rgb) * 2.0;
    col += texture(src, screenUV + t).rgb + texture(src, screenUV - t).rgb +
           texture(src, screenUV + vec2(t.x, -t.y)).rgb + texture(src, screenUV + vec2(-t.x, t.y)).rgb;
    fragColor = vec4(col / 16.0, 1.0);
}
