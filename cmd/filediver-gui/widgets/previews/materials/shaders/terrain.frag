#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Painted terrain (FORK.md 153, terrain_material.go): every height sample has two ground
// materials and how much of the second; the four samples around a spot are blended.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec3 objPosition;
in mat3 dbg_fragTBN;
in mat3 dbg_fragITBN;

uniform sampler2DArray ground_colors; // rgb display colour
uniform sampler2DArray ground_nars;   // normal x and y, occlusion, roughness
uniform usampler2D ground_paint;      // layer of the first, layer of the second, share

uniform vec4 terrainArea; // smallest x and y, metres per sample
uniform float groundTiling;

void main() {
    ivec2 last = textureSize(ground_paint, 0) - 1;
    vec2 at = clamp((objPosition.xy - terrainArea.xy) / terrainArea.zw, vec2(0.0), vec2(last));
    ivec2 corner = min(ivec2(at), last - 1);
    vec2 f = at - vec2(corner);
    vec2 uv = objPosition.xy * groundTiling;
    vec2 dx = dFdx(uv), dy = dFdy(uv);

    vec3 color = vec3(0.0);
    vec4 nar = vec4(0.0);
    for (int i = 0; i < 4; i++) {
        ivec2 step = ivec2(i & 1, i >> 1);
        uvec4 paint = texelFetch(ground_paint, corner + step, 0);
        float weight = mix(1.0 - f.x, f.x, float(step.x)) * mix(1.0 - f.y, f.y, float(step.y));
        float share = float(paint.b) / 255.0;
        for (int j = 0; j < 2; j++) {
            float w = weight * (j == 0 ? 1.0 - share : share);
            if (w > 0.001) {
                vec3 spot = vec3(uv, float(j == 0 ? paint.r : paint.g));
                color += w * textureGrad(ground_colors, spot, dx, dy).rgb;
                nar += w * textureGrad(ground_nars, spot, dx, dy);
            }
        }
    }

    vec3 up = normalize(dbg_fragTBN[2]);
    vec3 east = normalize(dbg_fragTBN[0] - up * dot(up, dbg_fragTBN[0]));
    vec3 north = cross(up, east);
    vec2 n = nar.xy * 2.0 - 1.0; // y points against the texture's v
    vec3 normal = east * n.x - north * n.y + up * sqrt(max(0.0, 1.0 - dot(n, n)));
    fragColor = calculateLighting(vec4(color, 1.0), clamp(nar.w, 0.05, 1.0), 0.0, 0.0, nar.z, normalize(dbg_fragITBN * normal), 1.0, 1.0);
}
