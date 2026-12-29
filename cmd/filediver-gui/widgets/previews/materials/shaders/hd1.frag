#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Materials of the first Helldivers game (FORK.md 125 and 133, hd1_material.go): specular
// and glossiness instead of metalness and roughness, lit by the preview's lights.
// Ground that mixes several materials: hd1_ground.frag. Swaying plants: object.vert.
// Left out: decay and cloaking, which only the running game turns on.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1; // vertex colour: red, green
in vec2 fragUV2; // vertex colour: blue, opacity
in vec3 fragInstPosition;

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
uniform sampler2D scanline_map;           // rgb tint, a strength

// which of the maps above there are, in the same order
uniform int hd1Maps[11];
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
#define HAS_SCANLINES          (hd1Maps[10] != 0)

uniform int hd1Blend; // hd1.Blend
const int BLEND_CUTOUT = 1;
const int BLEND_ALPHA = 2;
const int BLEND_GLOW = 3;

uniform int hd1Traits; // hd1.Traits
const int TRAIT_TINT = 1;
const int TRAIT_WATER = 2;
const int TRAIT_MOVE_DIFFUSE = 4;
const int TRAIT_MOVE_NORMAL = 8;
const int TRAIT_MOVE_MATERIAL = 16;
const int TRAIT_MOVE_LIGHT = 32;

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
uniform float time;
uniform vec2 uv_speed;
uniform vec2 uv_steps;
uniform float uv_rotation_speed;
uniform vec2 uv_rotation_pivot;
uniform float pulse_amplitude;
uniform float pulse_frequency;
uniform float scanline_intensity;
uniform vec2 scanline_size;
uniform vec2 scanline_speed;
uniform vec2 layer0_normal_tile_scale;
uniform vec2 layer1_normal_tile_scale;
uniform vec2 layer0_normal_tile_scroll_speed;
uniform vec2 layer1_normal_tile_scroll_speed;
uniform float normal_contrast;
uniform vec3 surface_albedo;
uniform vec3 depth_color;
uniform vec2 fresnel_settings;
uniform float specular_mask;

bool does(int trait) { return (hd1Traits & trait) != 0; }

// The texture coordinates of a map that uv_speed or uv_rotation_speed may move.
vec2 mapUV(int trait) {
    if (!does(trait)) {
        return fragUV0;
    }
    if (uv_rotation_speed != 0.0) {
        float a = time * uv_rotation_speed;
        vec2 p = fragUV0 - uv_rotation_pivot;
        return vec2(p.x * cos(a) + p.y * sin(a), p.y * cos(a) - p.x * sin(a)) + uv_rotation_pivot;
    }
    vec2 move = time * uv_speed;
    if (uv_steps.x > 0.0 && uv_steps.y > 0.0) {
        move = floor(move * uv_steps) / uv_steps; // jumps from picture to picture
    }
    return fragUV0 + fract(move);
}

// Water: two layers of waves drift over each other; seen from the side it shows its
// surface, seen from above what it is like in depth.
vec4 water(vec3 view) {
    vec2 a = texture(normal_map, fragUV0 * layer0_normal_tile_scale + time * layer0_normal_tile_scroll_speed).rg;
    vec2 b = texture(normal_map, fragUV0 * layer1_normal_tile_scale + time * layer1_normal_tile_scroll_speed).rg;
    vec3 n = normalize(vec3((a + b - 1.0) * 2.0 * normal_contrast, 1.0));
    n.x = -n.x;
    if (view.z < 0.0) {
        n = -n;
    }
    float edge = pow(max(1.0 - clamp(dot(n, view), 0.0, 1.0), 0.0001), fresnel_settings.y);
    float amount = clamp(mix(fresnel_settings.x, 1.0, edge), 0.0, 1.0);
    vec3 base = pow(clamp(surface_albedo, 0.0, 1.0), vec3(0.65));
    vec3 lit = calculateLighting(vec4(base, 1.0), 0.15, 0.0, clamp(specular_mask, 0.0, 1.0) * 0.15, 1.0, n, 1.0, 1.0).rgb;
    float alpha = mix(0.75, 1.0, amount);
    return vec4(mix(pow(clamp(depth_color, 0.0, 1.0), vec3(0.65)), lit, amount) * alpha, alpha);
}

vec3 unpackNormal(vec4 t, float strength) {
    vec2 xy = (t.rg * 2.0 - 1.0) * strength;
    return vec3(xy, sqrt(max(0.0, 1.0 - dot(xy, xy))));
}

void main() {
    vec3 view = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 up = normalize(fragTangentUpDir);

    if (does(TRAIT_WATER)) {
        fragColor = water(view);
        return;
    }

    vec4 vertexColor = vec4(fragUV1, fragUV2);
    float pulse = 1.0 + pulse_amplitude * (1.0 + sin(time * pulse_frequency * 6.2831853));

    vec4 diffuse = vec4(diffuse_rgb, 1.0);
    if (HAS_DIFFUSE) {
        diffuse *= texture(diffuse_map, mapUV(TRAIT_MOVE_DIFFUSE));
    }

    if (hd1Blend == BLEND_GLOW) {
        float edge = pow(max(1.0 - abs(view.z), 0.0001), fresnel_params.z);
        float strength = mix(fresnel_params.x, fresnel_params.y, edge) * diffuse.a * intensity * pulse;
        if (does(TRAIT_TINT)) {
            diffuse.rgb *= vertexColor.rgb * vertexColor.a;
        }
        fragColor = vec4(max(diffuse.rgb * color * strength, 0.0), 0.0);
        return;
    }
    if (hd1Blend == BLEND_CUTOUT && diffuse.a < 0.5) {
        discard;
    }
    if (HAS_DIFFUSE) {
        diffuse.rgb *= tint_rgb * 2.0;
    }
    if (HAS_SCANLINES) {
        vec4 line = texture(scanline_map, fragUV0 * scanline_size + fract(time * scanline_speed));
        diffuse.rgb *= mix(vec3(1.0), line.rgb, line.a * scanline_intensity);
    } else if (does(TRAIT_TINT) && hd1Blend != BLEND_ALPHA) {
        diffuse.rgb *= vertexColor.rgb * vertexColor.rgb;
    }

    vec3 n = vec3(0.0, 0.0, 1.0);
    if (HAS_NORMAL) {
        n = unpackNormal(texture(normal_map, mapUV(TRAIT_MOVE_NORMAL)), normal_intensity);
    }
    vec2 surface = vec2(glossiness, specular);
    if (HAS_MATERIAL) {
        surface *= texture(material_map, mapUV(TRAIT_MOVE_MATERIAL)).rg;
    } else if (HAS_SPECULAR) {
        vec4 s = texture(specular_map, fragUV0);
        surface *= vec2(s.a, dot(s.rgb, vec3(1.0 / 3.0)));
    }
    if (HAS_DETAIL_NORMAL) {
        vec3 detail = unpackNormal(texture(detail_normal_map, mapUV(TRAIT_MOVE_NORMAL) * detail_uv_scale), 1.0);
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
        vec2 uv = vec2(fragInstPosition.x, -fragInstPosition.z) / projected_texture_uv_scale;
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
        lit.rgb += texture(self_illumination_map, mapUV(TRAIT_MOVE_LIGHT)).rgb * self_illumination_multiplier * pulse;
    }
    lit.rgb += self_illumination_color * tint_rgb;

    float alpha = hd1Blend == BLEND_ALPHA ? clamp(diffuse.a, 0.0, 1.0) : 1.0;
    fragColor = vec4(lit.rgb * alpha, alpha);
}
