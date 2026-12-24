#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Materials of the first Helldivers game (FORK.md 125 and 133, hd1_material.go): specular
// and glossiness instead of metalness and roughness, lit by the preview's lights.
// Left out: decay, cloaking, pulsing, animated texture coordinates, vertex colours and the
// ground materials that mix several textures.

#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec3 fragPosition;

uniform sampler2D diffuse_map;            // rgb colour, a opacity
uniform sampler2D normal_map;             // rg
uniform sampler2D material_map;           // r glossiness, g specular strength
uniform sampler2D self_illumination_map;  // rgb light
uniform sampler2D specular_map;           // rgb specular colour, a glossiness
uniform sampler2D detail_normal_map;      // the same as above, repeated finely
uniform sampler2D detail_material_map;
uniform sampler2D projected_texture;      // laid on the parts that face up
uniform sampler2D projected_normal_map;
uniform sampler2D projected_material_map;

// which of the maps above there are, in the same order
uniform int hd1Maps[10];
#define HAS_DIFFUSE            (hd1Maps[0] != 0)
#define HAS_NORMAL             (hd1Maps[1] != 0)
#define HAS_MATERIAL           (hd1Maps[2] != 0)
#define HAS_SELF_ILLUMINATION  (hd1Maps[3] != 0)
#define HAS_SPECULAR           (hd1Maps[4] != 0)
#define HAS_DETAIL_NORMAL      (hd1Maps[5] != 0)
#define HAS_DETAIL_MATERIAL    (hd1Maps[6] != 0)
#define HAS_PROJECTED          (hd1Maps[7] != 0)
#define HAS_PROJECTED_NORMAL   (hd1Maps[8] != 0)
#define HAS_PROJECTED_MATERIAL (hd1Maps[9] != 0)

uniform int hd1Blend; // hd1.Blend
const int BLEND_CUTOUT = 1;
const int BLEND_ALPHA = 2;
const int BLEND_GLOW = 3;

uniform vec3 diffuse_rgb;
uniform vec3 tint_rgb;
uniform float glossiness;
uniform float specular;
uniform float normal_intensity;
uniform float normal_world_positive_z_blend;
uniform float fresnel_power;
uniform float fresnel_intensity;
uniform float self_illumination_multiplier;
uniform vec3 self_illumination_color;
uniform vec2 detail_uv_scale;
uniform float projected_texture_normal_weight;
uniform vec2 projected_texture_threshold;
uniform float projected_texture_sharpness;
uniform vec2 projected_texture_uv_scale;
uniform vec3 color;
uniform float intensity;
uniform vec3 fresnel_params;

vec3 unpackNormal(vec4 t, float strength) {
    vec2 xy = (t.rg * 2.0 - 1.0) * strength;
    return vec3(xy, sqrt(max(0.0, 1.0 - dot(xy, xy))));
}

void main() {
    vec3 view = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 up = normalize(fragTangentUpDir);

    vec4 diffuse = vec4(diffuse_rgb, 1.0);
    if (HAS_DIFFUSE) {
        diffuse *= texture(diffuse_map, fragUV0);
    }

    if (hd1Blend == BLEND_GLOW) {
        float edge = pow(max(1.0 - abs(view.z), 0.0001), fresnel_params.z);
        float strength = mix(fresnel_params.x, fresnel_params.y, edge) * diffuse.a * intensity;
        fragColor = vec4(max(diffuse.rgb * color * strength, 0.0), 0.0);
        return;
    }
    if (hd1Blend == BLEND_CUTOUT && diffuse.a < 0.5) {
        discard;
    }
    if (HAS_DIFFUSE) {
        diffuse.rgb *= tint_rgb * 2.0;
    }

    vec3 n = vec3(0.0, 0.0, 1.0);
    if (HAS_NORMAL) {
        n = unpackNormal(texture(normal_map, fragUV0), normal_intensity);
    }
    vec2 surface = vec2(glossiness, specular);
    if (HAS_MATERIAL) {
        surface *= texture(material_map, fragUV0).rg;
    } else if (HAS_SPECULAR) {
        vec4 s = texture(specular_map, fragUV0);
        surface *= vec2(s.a, dot(s.rgb, vec3(1.0 / 3.0)));
    }
    if (HAS_DETAIL_NORMAL) {
        vec3 detail = unpackNormal(texture(detail_normal_map, fragUV0 * detail_uv_scale), 1.0);
        n = vec3(n.xy + detail.xy, n.z * detail.z);
    }
    if (HAS_DETAIL_MATERIAL) {
        surface *= texture(detail_material_map, fragUV0 * detail_uv_scale).rg * 2.0;
    }
    n.x = -n.x;
    n = normalize(n);
    if (view.z < 0.0) {
        n = -n; // seen from behind, like the inside of a cape: light that side
    }

    if (HAS_PROJECTED) {
        // snow, sand and moss
        float facing = dot(normalize(mix(vec3(0.0, 0.0, 1.0), n, projected_texture_normal_weight)), up);
        float start = projected_texture_threshold.x;
        float amount = clamp((facing - start) / max((1.0 - start) * projected_texture_threshold.y, 0.0001), 0.0, 1.0);
        vec2 uv = vec2(fragPosition.x, -fragPosition.z) / projected_texture_uv_scale;
        vec4 layer = texture(projected_texture, uv);
        amount = amount < 0.5 ? 2.0 * amount * layer.a : 1.0 - 2.0 * (1.0 - layer.a) * (1.0 - amount);
        amount = clamp(amount * projected_texture_sharpness - (projected_texture_sharpness - 1.0) * 0.5, 0.0, 1.0);
        diffuse.rgb = mix(diffuse.rgb, layer.rgb, amount);
        vec3 layerNormal = up;
        if (HAS_PROJECTED_NORMAL) {
            vec3 t = unpackNormal(texture(projected_normal_map, uv), normal_intensity);
            vec3 side = normalize(cross(up, vec3(0.0, 1.0, 0.0)) + vec3(0.0001));
            layerNormal = side * t.x + cross(up, side) * t.y + up * t.z;
        }
        n = normalize(mix(n, layerNormal, amount));
        if (HAS_PROJECTED_MATERIAL) {
            surface = mix(surface, texture(projected_material_map, uv).rg, amount);
        }
    }
    n = normalize(mix(n, up, normal_world_positive_z_blend) + vec3(0.0, 0.0, 0.0001));

    diffuse.rgb *= 1.0 + fresnel_intensity * pow(max(1.0 - clamp(dot(n, view), 0.0, 1.0), 0.0001), fresnel_power);

    // the game's lights are brighter than the preview's: most colour maps are
    // dark (0.15 on average), and look nearly black without this
    vec3 base = pow(clamp(diffuse.rgb, 0.0, 1.0), vec3(0.65));
    float roughness = clamp(1.0 - surface.r, 0.15, 1.0);
    vec4 lit = calculateLighting(vec4(base, 1.0), roughness, 0.0, clamp(surface.g, 0.0, 1.0) * 0.15, 1.0, n, 1.0, 1.0);
    if (HAS_SELF_ILLUMINATION) {
        lit.rgb += texture(self_illumination_map, fragUV0).rgb * self_illumination_multiplier;
    }
    lit.rgb += self_illumination_color * tint_rgb;

    float alpha = hd1Blend == BLEND_ALPHA ? clamp(diffuse.a, 0.0, 1.0) : 1.0;
    fragColor = vec4(lit.rgb * alpha, alpha);
}
