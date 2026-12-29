#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Energy shields (FORK.md 71): an approximation of the game's uber_shield / energy_shield
// shaders. A see-through glow, brightest at the rim (fresnel), in the material's own
// colour, broken up by the material's scrolling noise and normal textures. Output is
// premultiplied: the viewport blends it with ONE, ONE_MINUS_SRC_ALPHA.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

layout(shared, binding = 0) uniform ShieldBlock {
    vec3 color;
    float color_mult;
    float opacity_core;
    float opacity_rim;
    float opacity_fresnel_exp;
    float final_opacity_mult;
    vec2 noise_01_tile;
    vec2 noise_01_speed;
    vec3 noise_01_channel;
    vec2 normal_01_tile;
    vec2 normal_01_speed;
    float normal_01_str;
};

uniform sampler2D noise_map_01;
uniform sampler2D normal_map_01;
uniform float time;

void main() {
    vec2 noiseTile = dot(noise_01_tile, noise_01_tile) > 0.0 ? noise_01_tile : vec2(3.0);
    vec2 normalTile = dot(normal_01_tile, normal_01_tile) > 0.0 ? normal_01_tile : noiseTile;

    // Normal texture ripples (a black dummy texture means "flat").
    vec3 nrmSample = texture(normal_map_01, fragUV0 * normalTile + normal_01_speed * time).xyz;
    vec2 ripple = (nrmSample.x + nrmSample.y) > 0.02 ? nrmSample.xy * 2.0 - 1.0 : vec2(0.0);
    vec3 n = normalize(vec3(ripple * clamp(normal_01_str, 0.0, 1.0) * 0.5, 1.0));

    vec3 v = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    float ndv = abs(dot(n, v));
    float fexp = opacity_fresnel_exp > 0.0 ? clamp(opacity_fresnel_exp, 1.0, 8.0) : 3.0;
    float rim = pow(1.0 - ndv, fexp);

    vec3 channel = dot(noise_01_channel, noise_01_channel) > 0.0 ? noise_01_channel : vec3(1.0, 0.0, 0.0);
    float noise = clamp(dot(texture(noise_map_01, fragUV0 * noiseTile + noise_01_speed * time).rgb, channel), 0.0, 1.0);

    // The game's colours are HDR and often very dark before its bloom (0, 0.01, 0.05 x 5):
    // keep the hue, set the brightness here.
    float peak = max(max(color.r, color.g), color.b);
    vec3 tint = peak > 1e-4 ? color / peak : vec3(0.35, 0.6, 1.0);

    float core = opacity_core > 0.0 ? opacity_core : 0.35;
    float rimOpacity = opacity_rim > 0.0 ? opacity_rim : 1.0;
    float alpha = clamp(mix(core * 0.3, rimOpacity, rim) + 0.25 * noise, 0.0, 1.0);
    vec3 glow = tint * (0.35 + 1.6 * rim + 0.8 * noise);

    fragColor = vec4(glow * alpha, alpha * 0.35);
}
