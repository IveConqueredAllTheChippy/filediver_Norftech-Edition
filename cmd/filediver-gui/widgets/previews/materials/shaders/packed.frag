#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Packed PBR families (FORK.md 113, packed_material.go): a look-alike for the base shaders
// that keep colour, metalness, roughness and occlusion in two or three packed textures.
// Channel meanings follow the slot names, not the game's shader code.
//   layout 0 "nar": base_color_metal_map rgb colour, a metal; normal_xy_ao_rough_map rg normal,
//                   b occlusion, a roughness
//   layout 1 "mra": (copied into the same samplers) albedo rgb; mra r metal, g roughness,
//                   b occlusion; normal rg normal

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D base_color_metal_map;
uniform sampler2D normal_xy_ao_rough_map;
uniform sampler2D normal;
uniform sampler2D emissive_map;
uniform sampler2D opacity_clip_map;
uniform int packedLayout;
uniform bool hasEmissive;
uniform bool hasClip;

void main() {
    if (hasClip && texture(opacity_clip_map, fragUV0).r < 0.5) {
        discard;
    }
    vec4 color = texture(base_color_metal_map, fragUV0);
    vec4 data = texture(normal_xy_ao_rough_map, fragUV0);
    float metallic, roughness, ao;
    vec2 nxy;
    if (packedLayout == 1) {
        metallic = data.r;
        roughness = data.g;
        ao = data.b;
        nxy = texture(normal, fragUV0).rg;
    } else {
        metallic = color.a;
        roughness = data.a;
        ao = data.b;
        nxy = data.rg;
    }
    vec3 n = vec3(nxy * 2.0 - 1.0, 0.0);
    n.z = sqrt(max(0.0, 1.0 - dot(n.xy, n.xy)));
    n.x = -n.x;
    n = normalize(n);
    roughness = clamp(roughness, 0.05, 1.0);
    // the colour maps hold linear values (gridharness -texprobe: means of 0.05-0.10 on
    // painted props); sqrt brings them near display values, as the building and squid
    // shaders do, else large dark panels draw almost black
    vec3 base = sqrt(clamp(color.rgb, 0.0, 1.0));
    vec4 lit = calculateLighting(vec4(base, 1.0), roughness, clamp(metallic, 0.0, 1.0), 0.0, clamp(ao, 0.0, 1.0), n, 1.0, 1.0);
    if (hasEmissive) {
        lit.rgb += texture(emissive_map, fragUV0).rgb;
    }
    fragColor = vec4(lit.rgb, 1.0);
}
