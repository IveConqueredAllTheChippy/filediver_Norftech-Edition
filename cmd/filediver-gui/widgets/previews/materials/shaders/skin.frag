#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Bare skin on armour (FORK.md 138, skin_material.go).
//   grayscale_skin       r = position in the tone table
//   color_roughness_lut  one layer per skin tone, colour along x (all rows alike); display
//                        values like the armour and cape tables: read as linear, even the
//                        darkest of the five tones would be a pale grey
//   normal_specular_ao   rg normal, b between the min and max gloss settings, a occlusion
//   detail_normals       rg fine normal, tiled five times

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D grayscale_skin;
uniform sampler2DArray color_roughness_lut;
uniform sampler2D normal_specular_ao;
uniform sampler2D detail_normals;
uniform sampler2D color_specular_b;

// names as in the material files, so they are filled from them and show in Material Settings
layout(shared, binding = 0) uniform SkinSettingsBlock {
    float tone_variation;
    // fork: the game's shader also darkens the colour by its own brightness (its mix with
    // color_specular_b, black on these armours, while blur_subdermal is above 0). That pulls
    // the tones together and darkens them all, so it is off unless ticked.
    bool game_under_skin_mix;
    float blur_subdermal;
    float min_specular;
    float max_specular;
    vec3 min_specular_subdermal;
    vec3 max_specular_subdermal;
};

vec3 unpackNormal(vec2 xy) {
    vec2 n = xy * 2.0 - 1.0;
    return normalize(vec3(n, sqrt(max(0.0, 1.0 - dot(n, n)))));
}

void main() {
    // clamped: the tables are light at one end and dark at the other, wrapping would mix them
    float width = float(textureSize(color_roughness_lut, 0).x);
    float x = clamp(texture(grayscale_skin, fragUV0).r, 0.5 / width, 1.0 - 0.5 / width);
    vec3 color = textureLod(color_roughness_lut, vec3(x, 0.5, max(tone_variation, 0.0)), 0.0).rgb;
    if (game_under_skin_mix && blur_subdermal > 0.0) {
        // the layer under the skin: takes over by the skin colour's own brightness
        vec3 under = texture(color_specular_b, fragUV0).rgb;
        color = sRGBToIntensity(color);
        color = sRGBFromIntensity(mix(color, under, dot(color, vec3(0.3, 0.59, 0.11))));
    }

    vec4 data = texture(normal_specular_ao, fragUV0);
    vec3 n = unpackNormal(data.rg);
    vec3 soft = normalize(vec3(-n.x, n.yz));
    vec3 detail = unpackNormal(texture(detail_normals, fragUV0 * 5.0).rg);
    n = normalize(vec3(n.xy + detail.xy, n.z));
    n.x = -n.x;

    float roughness = clamp(mix(min_specular_subdermal.x, max_specular_subdermal.x, data.b), 0.0, 1.0) * 0.955 + 0.045;
    float specular = clamp(mix(min_specular, max_specular, data.b), 0.0, 1.0) * 0.08;

    // fork (FORK.md 271): light spreads below the skin; the reach is that of the crew's heads
    fragColor = calculateSkinLighting(vec4(clamp(color, 0.0, 1.0), 1.0), roughness, specular, vec3(1.0, 0.45, 0.33), data.a, n, soft);
}
