#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// The heads of the ship's crew (FORK.md 271, head_material.go), base shader skin_human.
//   color_roughness      rgb colour, a = position between min and max roughness (not see-through:
//                        the plain fallback cut holes into the faces with it)
//   normal_specular_ao   rg normal, b = position in the under-skin colour, a = occlusion
//   color_specular_b     colour of the layer under the skin, black on nearly every head

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D color_roughness;
uniform sampler2D normal_specular_ao;
uniform sampler2D color_specular_b;

// names as in the material files, so they are filled from them and show in Material Settings
layout(shared, binding = 0) uniform HeadSettingsBlock {
    // fork: as for the skin on armour (skin.frag): the game mixes in the layer under the skin by
    // the skin's own brightness; with that layer black it only darkens, so it is off unless ticked
    bool game_under_skin_mix;
    float blur_subdermal;
    float min_roughness;
    float max_roughness;
    float min_roughness_subdermal;
    float max_roughness_subdermal;
    float min_specular;
    float max_specular;
    vec3 min_specular_subdermal;
    vec3 max_specular_subdermal;
    float min_subsurface_opacity;
    float max_subsurface_opacity;
    float subdermal_normal_smoothen;
    float micro_ao;
};

void main() {
    vec4 skin = texture(color_roughness, fragUV0);
    vec4 data = texture(normal_specular_ao, fragUV0);
    vec3 color = skin.rgb;
    if (game_under_skin_mix && blur_subdermal > 0.0) {
        vec3 linear = sRGBToIntensity(color);
        vec3 under = sRGBToIntensity(textureLod(color_specular_b, fragUV0, log2(max(blur_subdermal, 1.0))).rgb);
        color = sRGBFromIntensity(mix(linear, under, clamp(dot(linear, vec3(0.3, 0.59, 0.11)), 0.0, 1.0)));
    }

    vec2 xy = data.rg * 2.0 - 1.0;
    vec3 n = normalize(vec3(-xy.x, xy.y, sqrt(max(0.0, 1.0 - dot(xy, xy)))));

    // the game draws skin with two highlights, the surface on one pixel and the layer below on the
    // next; here one highlight lies between the two
    float roughness = 0.5 * (clamp(mix(min_roughness, max_roughness, skin.a), 0.0, 1.0)
        + clamp(mix(min_roughness_subdermal, max_roughness_subdermal, data.b), 0.0, 1.0)) * 0.955 + 0.045;
    float specular = clamp(mix(min_specular, max_specular, data.b), 0.0, 1.0) * 0.08;
    // the colour light takes on below the skin says how far each colour spreads there
    vec3 below = clamp(mix(min_specular_subdermal, max_specular_subdermal, data.b), 0.0, 1.0);
    float opacity = clamp(mix(min_subsurface_opacity, max_subsurface_opacity, data.a), 0.0, 1.0);
    vec3 scatter = below / max(max(below.r, max(below.g, below.b)), 0.001) * opacity;

    // pores and creases darken the skin seen straight on
    float ao = data.a;
    float facing = viewFacing(n);
    if (facing >= 0.0) {
        ao *= mix(1.0, 1.0 - clamp(micro_ao, 0.0, 1.0) * (1.0 - skin.a), facing);
    }

    vec3 soft = normalize(mix(n, vec3(0.0, 0.0, 1.0), clamp(subdermal_normal_smoothen, 0.0, 1.0) * 0.5));
    fragColor = calculateSkinLighting(vec4(color, 1.0), roughness, specular, scatter, ao, n, soft);
}
