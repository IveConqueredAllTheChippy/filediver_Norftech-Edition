#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Viewport background: vertical gradient with a soft vignette and a little dither against banding.
in vec2 screenUV;
out vec4 fragColor;

uniform vec3 topColor;
uniform vec3 bottomColor;
uniform float vignette;

void main() {
    float t = smoothstep(0.0, 1.0, screenUV.y);
    vec3 color = mix(bottomColor, topColor, t);
    vec2 d = screenUV - vec2(0.5, 0.55);
    color *= 1.0 - vignette * dot(d, d) * 1.6;
    float noise = fract(sin(dot(gl_FragCoord.xy, vec2(12.9898, 78.233))) * 43758.5453);
    color += (noise - 0.5) / 255.0;
    fragColor = vec4(color, 1.0);
}
