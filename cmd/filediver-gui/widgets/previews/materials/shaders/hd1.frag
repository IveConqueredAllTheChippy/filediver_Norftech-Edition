#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Materials of the first Helldivers game (FORK.md 125, hd1_material.go): specular and
// glossiness instead of metalness and roughness. A look-alike for the preview.
//   diffuse_map: rgb colour, a opacity
//   normal_map: rg normal
//   material_map: r specular strength, g glossiness, b occlusion
//   self_illumination_map: rgb light

#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D diffuse_map;
uniform sampler2D normal_map;
uniform sampler2D material_map;
uniform sampler2D self_illumination_map;
uniform ivec4 hd1Maps; // which of the maps above there are
uniform vec3 hd1Color;
uniform float hd1Glossiness;
uniform float hd1Specular;

void main() {
    vec4 color = vec4(hd1Color, 1.0);
    if (hd1Maps.x != 0) {
        color = texture(diffuse_map, fragUV0) * color;
    }
    if (color.a < 0.5) {
        discard;
    }

    vec3 n = vec3(0.0, 0.0, 1.0);
    if (hd1Maps.y != 0) {
        n.xy = texture(normal_map, fragUV0).rg * 2.0 - 1.0;
        n.z = sqrt(max(0.0, 1.0 - dot(n.xy, n.xy)));
        n.x = -n.x;
        n = normalize(n);
    }
    if (fragTangentViewPosition.z < fragTangentFragmentPosition.z) {
        n = -n; // seen from behind, like the inside of a cape: light that side
    }

    vec3 surface = vec3(1.0);
    if (hd1Maps.z != 0) {
        surface = texture(material_map, fragUV0).rgb;
    }
    float specular = clamp(surface.r * hd1Specular, 0.0, 1.0) * 0.5;
    float roughness = clamp(1.0 - surface.g * hd1Glossiness, 0.15, 1.0);

    // the game's lights are brighter than the preview's: most colour maps are
    // dark (0.15 on average), and look nearly black without this
    vec3 base = pow(clamp(color.rgb, 0.0, 1.0), vec3(0.65));
    vec4 lit = calculateLighting(vec4(base, 1.0), roughness, 0.0, specular, surface.b, n, 1.0, 1.0);
    if (hd1Maps.w != 0) {
        lit.rgb += texture(self_illumination_map, fragUV0).rgb;
    }
    fragColor = vec4(lit.rgb, 1.0);
}
