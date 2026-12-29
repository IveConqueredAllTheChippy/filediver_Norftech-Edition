#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Ground of the first Helldivers game (FORK.md 250, hd1_material.go): up to three materials
// laid over a first one, where the red, green and blue of the vertex colours say. The
// second and third show first where their diffuse map's opacity (a height) is high.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1; // vertex colour: red, green
in vec2 fragUV2; // vertex colour: blue, opacity
in vec3 fragInstPosition;
in mat4 instanceModel;

uniform sampler2D diffuse_map;
uniform sampler2D normal_map;   // rg
uniform sampler2D material_map; // r glossiness, g specular strength
uniform sampler2D first_blend_diffuse_map;
uniform sampler2D first_blend_normal_map;
uniform sampler2D first_blend_material_map;
uniform sampler2D second_blend_diffuse_map;
uniform sampler2D second_blend_normal_map;
uniform sampler2D second_blend_material_map;
uniform sampler2D third_blend_diffuse_map;
uniform sampler2D third_blend_normal_map;
uniform sampler2D third_blend_material_map;

// which of the maps above there are, in the same order
uniform int hd1Maps[12];

uniform vec2 base_map_scale;
uniform float glossiness;
uniform float specular;
uniform vec2 red_maps_scale;
uniform float red_mask_sharpness;
uniform float red_glossiness;
uniform float red_specular;
uniform vec2 green_maps_scale;
uniform float green_mask_sharpness;
uniform float green_glossiness;
uniform float green_specular;
uniform vec2 blue_maps_scale;
uniform float blue_mask_sharpness;
uniform float blue_glossiness;
uniform float blue_specular;

struct Surface {
    vec4 color;   // a: height
    vec2 normal;  // -1 to 1
    vec2 surface; // glossiness, specular strength
};

// Each map is only looked up where there is one. Lookups stay outside of branches that
// depend on the pixel, so that the right mip level is picked.
#define LAYER(res, first, diffuseMap, normalMap, materialMap, uv, gloss, spec) \
    Surface res = Surface(vec4(0.5), vec2(0.0), vec2(gloss, spec)); \
    if (hd1Maps[first] != 0) { res.color = texture(diffuseMap, uv); } \
    if (hd1Maps[first + 1] != 0) { res.normal = texture(normalMap, uv).rg * 2.0 - 1.0; } \
    if (hd1Maps[first + 2] != 0) { res.surface = texture(materialMap, uv).rg; }

bool has(int first) { return hd1Maps[first] + hd1Maps[first + 1] + hd1Maps[first + 2] != 0; }

float weight(float mask, float height, float sharpness) {
    float w = mask < 0.5 ? mask * height : 1.0 - (2.0 - height) * (1.0 - mask);
    return mask <= 0.0 ? 0.0 : clamp(w * sharpness - (sharpness - 1.0) * 0.5, 0.0, 1.0);
}

void lay(inout Surface below, Surface layer, float amount) {
    below.color.rgb = mix(below.color.rgb, layer.color.rgb, amount);
    below.normal = mix(below.normal, layer.normal, amount);
    below.surface = mix(below.surface, layer.surface, amount);
}

void main() {
    vec3 mask = vec3(fragUV1, fragUV2.x);
    bool flat_ = base_map_scale == vec2(0.0);
    vec2 baseUV = flat_ ? vec2(fragInstPosition.x, -fragInstPosition.z) * 0.05 : fragUV0 * base_map_scale;

    LAYER(ground, 0, diffuse_map, normal_map, material_map, baseUV, glossiness, specular)
    if (flat_) {
        // its bumps don't turn with the piece of ground
        mat2 turn = mat2(instanceModel[0].x, -instanceModel[0].z, instanceModel[1].x, -instanceModel[1].z);
        ground.normal = (ground.normal * turn) / max(length(turn[0]), 0.0001);
    }
    LAYER(red, 3, first_blend_diffuse_map, first_blend_normal_map, first_blend_material_map, fragUV0 * red_maps_scale, red_glossiness, red_specular)
    LAYER(green, 6, second_blend_diffuse_map, second_blend_normal_map, second_blend_material_map, fragUV0 * green_maps_scale, green_glossiness, green_specular)
    LAYER(blue, 9, third_blend_diffuse_map, third_blend_normal_map, third_blend_material_map, fragUV0 * blue_maps_scale, blue_glossiness, blue_specular)

    float height = 0.5;
    if (has(3)) {
        lay(ground, red, weight(mask.r, 1.0, red_mask_sharpness));
    }
    if (has(6)) {
        float amount = weight(mask.g, green.color.a + 0.5, green_mask_sharpness);
        lay(ground, green, amount);
        height = mix(0.5, green.color.a, amount);
    }
    if (has(9)) {
        lay(ground, blue, weight(mask.b, blue.color.a - height + 1.0, blue_mask_sharpness));
    }

    vec3 n = vec3(ground.normal, sqrt(max(0.0, 1.0 - dot(ground.normal, ground.normal))));
    n.x = -n.x;
    n = normalize(n);
    vec3 view = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    if (view.z < 0.0) {
        n = -n;
    }
    // brighter than in the file, as in hd1.frag
    vec3 base = pow(clamp(ground.color.rgb, 0.0, 1.0), vec3(0.65));
    float roughness = clamp(1.0 - ground.surface.r, 0.15, 1.0);
    fragColor = vec4(calculateLighting(vec4(base, 1.0), roughness, 0.0, clamp(ground.surface.g, 0.0, 1.0) * 0.15, 1.0, n, 1.0, 1.0).rgb, 1.0);
}
