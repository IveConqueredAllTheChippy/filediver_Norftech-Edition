#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Projected decals (FORK.md 155, decal_material.go): a box throws its picture along its own Y
// onto whatever is drawn inside it. Rebuilt from the game's decal shaders.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

flat in mat4 worldToBox;
flat in mat4 clipToWorld;
flat in int mirrored;

uniform sampler2D color_map;   // blood: the colours by thickness
uniform sampler2D normal_map;  // blood: its fine structure
uniform sampler2D opacity_clip_map; // blood: thickness and colour position
uniform sampler2D scene_depth;

uniform vec4 decalViewport; // x, y, width, height
uniform int decalFlat;      // nothing to throw it on: show the picture in the middle of the box
uniform int decalBlood;
uniform int decalAlpha;     // 0: alpha of the colour, 1: its red (the colour is white), 2: the opacity map
uniform int decalGrey;
uniform vec4 decalUV;       // scale, offset
uniform vec4 decalStrength; // colour opacity, normal opacity, normal strength, roughness (below 0: from the normal map)
uniform vec4 decalFade;     // angle start, angle end, exponent, along the box's axis; exponent 0: none
uniform vec4 bloodA;        // cutoff, second opacity: start, least, influence
uniform vec4 bloodB;        // tiling, normal intensity, dryness

vec3 worldAt(vec2 pixel, float depth) {
    vec4 p = clipToWorld * vec4((pixel - decalViewport.xy) / decalViewport.zw * 2.0 - 1.0, depth * 2.0 - 1.0, 1.0);
    return p.xyz / p.w;
}

// The step to the neighbour in one direction that lies on the same surface: the nearer one.
vec3 stepTo(vec3 here, float depth, ivec2 side) {
    ivec2 at = ivec2(gl_FragCoord.xy);
    float a = texelFetch(scene_depth, at + side, 0).r, b = texelFetch(scene_depth, at - side, 0).r;
    if (abs(a - depth) < abs(b - depth)) {
        return worldAt(gl_FragCoord.xy + vec2(side), a) - here;
    }
    return here - worldAt(gl_FragCoord.xy - vec2(side), b);
}

void main() {
    // only the far side of the box, so that the eye may be inside it
    if (gl_FrontFacing == (mirrored == 0)) {
        discard;
    }
    vec3 world, east, north; // the spot, and the steps to the next pixels
    if (decalFlat != 0) {
        vec3 from = (worldToBox * vec4(worldAt(gl_FragCoord.xy, 0.0), 1.0)).xyz;
        vec3 to = (worldToBox * vec4(worldAt(gl_FragCoord.xy, 1.0), 1.0)).xyz;
        world = (inverse(worldToBox) * vec4(mix(from, to, from.y / (from.y - to.y)), 1.0)).xyz;
        east = dFdx(world);
        north = dFdy(world);
    } else {
        float depth = texelFetch(scene_depth, ivec2(gl_FragCoord.xy), 0).r;
        world = worldAt(gl_FragCoord.xy, depth);
        east = stepTo(world, depth, ivec2(1, 0));
        north = stepTo(world, depth, ivec2(0, 1));
    }
    vec3 surface = normalize(cross(east, north));
    vec3 box = (worldToBox * vec4(world, 1.0)).xyz;
    if (any(greaterThan(abs(box), vec3(0.5)))) {
        discard;
    }
    vec2 at = vec2(box.x + 0.5, 0.5 - box.z);
    mat3 toBox = mat3(worldToBox);
    vec2 dx = (toBox * east).xz * vec2(1.0, -1.0), dy = (toBox * north).xz * vec2(1.0, -1.0);

    // it looks along its +Y, so what it shows faces -Y
    mat3 axes = inverse(toBox);
    vec3 right = normalize(axes[0]), up = -normalize(axes[1]), top = normalize(axes[2]);
    vec2 uv = at * decalUV.xy + decalUV.zw;
    vec3 color;
    float alpha, roughness, ao = 1.0;
    vec3 n = vec3(0.0, 0.0, 1.0);
    if (decalBlood != 0) {
        vec2 field = textureGrad(opacity_clip_map, uv, dx, dy).rg;
        float thin = 1.0 - clamp((field.r - bloodA.y) / (1.0 - bloodA.y), 0.0, 1.0);
        alpha = clamp((field.r - bloodA.x) * 20.0, 0.0, 1.0) * (1.0 + thin * bloodA.w * (bloodA.z - 1.0)) * decalStrength.x;
        vec4 fine = textureGrad(normal_map, uv * bloodB.x, dx * bloodB.x, dy * bloodB.x);
        color = pow(textureLod(color_map, vec2((fine.g - 0.5) * 2.0, field.g * 0.5 + 0.25), 0.0).rgb, vec3(1.0 + 0.33 * bloodB.z));
        roughness = clamp(fine.a + bloodB.z * 0.75 * (0.3 - fine.a), 0.0, 1.0);
        n.xy = (fine.rg - 0.5) * 2.0 * bloodB.y;
    } else {
        vec4 picture = textureGrad(color_map, uv, dx * decalUV.xy, dy * decalUV.xy);
        color = picture.rgb;
        alpha = picture.a;
        if (decalAlpha == 1) {
            alpha = picture.r;
            color = vec3(1.0);
        } else if (decalAlpha == 2) {
            alpha = textureGrad(opacity_clip_map, uv, dx * decalUV.xy, dy * decalUV.xy).r;
        }
        alpha *= decalStrength.x;
        if (decalGrey != 0) {
            color = vec3(sqrt(dot(color * color, vec3(0.212, 0.715, 0.072))));
        }
        vec4 nar = textureGrad(normal_map, uv, dx * decalUV.xy, dy * decalUV.xy);
        n.xy = (nar.rg - 0.5) * 2.0 * decalStrength.z;
        roughness = decalStrength.w < 0.0 ? nar.a : decalStrength.w;
        if (decalStrength.w < 0.0) {
            ao = nar.b;
        }
    }
    if (decalFade.z > 0.0 && decalFlat == 0) {
        float depthFade = 1.0 - clamp(abs(box.y) * 2.0, 0.0, 1.0);
        float facing = (decalFade.w != 0.0 ? abs(dot(up, surface)) : surface.y) + 1.0 - decalFade.y;
        alpha *= pow(max(depthFade * clamp(facing / max(decalFade.x - decalFade.y, 0.0001), 0.0, 1.0), 0.0), decalFade.z);
    }
    if (alpha < 0.001) {
        discard;
    }
    n.z = sqrt(max(0.0, 1.0 - dot(n.xy, n.xy)));
    vec3 normal = normalize(right * n.x + top * n.y + up * n.z);
    if (decalFlat == 0) {
        normal = normalize(mix(surface, normal, clamp(decalStrength.y, 0.0, 1.0)));
    } else if (dot(normal, fragTangentViewPosition - world) < 0.0) {
        normal = -normal;
    }
    fragColor = vec4(calculateLighting(vec4(color, 1.0), clamp(roughness, 0.05, 1.0), 0.0, 0.0, ao, normal, 1.0, 1.0).rgb, clamp(alpha, 0.0, 1.0));
}
