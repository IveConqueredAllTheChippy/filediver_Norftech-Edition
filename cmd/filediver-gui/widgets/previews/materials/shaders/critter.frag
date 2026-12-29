#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Ambient critters (FORK.md 94): a look-alike of the game's alien_dragonfly_mat and
// m_jellyfish_base effect shaders, made from their settings and textures (not the game's
// shader code). Output is premultiplied: the viewport blends it with ONE, ONE_MINUS_SRC_ALPHA.
//
// Dragonfly shader (swamp bugs, dragonflies): opacity is the data texture's alpha when
// use_data_tex is set (its red/green hold a normal map), else the albedo's brightness raised
// to luminocity_exp and shifted by lum_min_remap; opacity_threshold scales it. Glow is
// emissive_mult x the albedo, between min_emissive and max_emissive, masked by the albedo's
// alpha. Jellyfish shader (has "emissive"): the data texture's blue is the body mask, drawn
// as a cool glow.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

layout(shared, binding = 0) uniform CritterBlock {
    float luminocity_exp;
    float lum_min_remap;
    float opacity_threshold;
    float use_data_tex;
    float emissive_mult;
    float min_emissive;
    float max_emissive;
    float emissive;
    float roughness;
};

uniform sampler2D texture_map_e835d457; // albedo
uniform sampler2D data_texture;

void main() {
    vec4 data = texture(data_texture, fragUV0);
    if (emissive > 0.0) {
        // jellyfish
        float mask = data.b;
        float rim = pow(1.0 - abs(normalize(fragTangentViewPosition - fragTangentFragmentPosition).z), 2.0);
        vec3 glow = vec3(0.35, 0.75, 1.0) * clamp(emissive, 0.5, 4.0) * (0.25 + 0.75 * mask) * (0.6 + rim);
        float alpha = clamp(0.15 + 0.45 * mask + 0.3 * rim, 0.0, 0.85);
        fragColor = vec4(glow * alpha, alpha);
        return;
    }
    vec4 albedo = texture(texture_map_e835d457, fragUV0);
    float lum = dot(albedo.rgb, vec3(0.2126, 0.7152, 0.0722));
    float alpha;
    vec3 n = vec3(0.0, 0.0, 1.0);
    if (use_data_tex > 0.5) {
        alpha = data.a;
        vec2 nxy = data.rg * 2.0 - 1.0;
        n = normalize(vec3(nxy, sqrt(max(0.0, 1.0 - dot(nxy, nxy)))));
    } else {
        float e = luminocity_exp > 0.0 ? luminocity_exp : 1.0;
        alpha = (pow(lum, e) - lum_min_remap) / max(1.0 - lum_min_remap, 0.05);
    }
    float t = opacity_threshold > 0.0 ? opacity_threshold : 1.0;
    alpha = clamp(alpha * (0.5 + t), 0.0, 1.0);
    if (alpha < 0.02) {
        discard;
    }
    vec3 lit = calculateLighting(vec4(albedo.rgb, 1.0), roughness > 0.0 ? roughness : 0.8, 0.0, 0.1, 1.0, n, 1.0, 1.0).rgb;
    float glowAmount = clamp(emissive_mult / 20.0, 0.0, 3.0) * mix(min_emissive, max(max_emissive, min_emissive), lum);
    vec3 glow = albedo.rgb * glowAmount * (albedo.a > 0.0 ? albedo.a : 1.0);
    fragColor = vec4((lit + glow) * alpha, alpha);
}
