#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Sprites and models of Helldivers 2's particle effects (FORK.md 181).
layout(location = 0) in vec3 position;
layout(location = 1) in vec2 uv;       // from the top left
layout(location = 2) in vec4 color;    // as the effect gives it, brightness included
layout(location = 3) in vec4 life;     // 0 to 1, tile, seconds, number of the particle
layout(location = 4) in vec3 side;     // the sprite's right; a model's normal
layout(location = 5) in vec3 up;

uniform mat4 viewProjection;
uniform bool isModel;
uniform mat4 model;
uniform vec4 modelColor;
uniform vec4 modelLife;
uniform int kind;
uniform sampler2D tex0;
uniform sampler2D tex1;
uniform vec4 boundsMin; // w: number of frames
uniform vec4 boundsMax;
uniform vec4 lifeCurve;

out vec2 fragUV;
out vec4 fragColor;
flat out vec4 fragLife;
out vec3 fragPosition;
out vec3 fragSide;
out vec3 fragUp;
out vec3 fragNormal;

void main() {
    fragUV = uv;
    vec3 p = position;
    if (isModel) {
        fragColor = modelColor;
        fragLife = modelLife;
        vec3 n = side;
        if (kind == 10) { // the movement is in a texture: a column per vertex, a row per frame
            float frames = max(boundsMin.w, 1.0);
            float frame = floor(pow(clamp(modelLife.x, 0.0, 1.0), lifeCurve.x) * (frames - 1.0));
            vec2 at = vec2(uv.x, 1.0 - (1.0 - uv.y) - frame / frames);
            at.y = fract(uv.y + frame / frames);
            vec3 moved = mix(boundsMin.xyz, boundsMax.xyz, textureLod(tex0, at, 0.0).rgb) * 0.01;
            p = moved;
            n = textureLod(tex1, at, 0.0).rgb * 2.0 - 1.0;
        }
        p = (model * vec4(p, 1.0)).xyz;
        fragNormal = mat3(transpose(inverse(model))) * n;
        fragSide = vec3(0.0);
        fragUp = vec3(0.0);
    } else {
        fragColor = color;
        fragLife = life;
        fragSide = side;
        fragUp = up;
        fragNormal = cross(side, up);
    }
    fragPosition = p;
    gl_Position = viewProjection * vec4(p, 1.0);
}
