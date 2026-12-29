#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Glow effects (FORK.md 114, glowfx_material.go): eye and searchlight cones, the sample
// beacon, thruster flames, light volumes, beams. A look-alike made from the material
// settings, not the game's shaders. Light seen through a volume is brightest where the eye
// looks straight through it (the centre of a cone) and fades to nothing at its silhouette;
// fresnel shaders do the opposite and glow at the rim. A noise texture, where there is one,
// breaks it into streaks. Output is premultiplied: the viewport blends it with ONE,
// ONE_MINUS_SRC_ALPHA.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D glow_noise;
uniform vec3 glowTint;
uniform float glowStrength;
uniform float glowFresnelExp;
uniform float glowBaseOpacity;
uniform bool glowRim;
uniform bool glowHasNoise;
uniform vec2 glowNoiseTile;
uniform vec3 glowNoiseChannel;

void main() {
    vec3 v = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    float ndv = abs(v.z); // the mesh's own normal is +z in tangent space
    float shape = glowRim ? pow(1.0 - ndv, max(glowFresnelExp, 1.0)) : pow(ndv, glowFresnelExp);
    float noise = 1.0;
    if (glowHasNoise) {
        float n = clamp(dot(texture(glow_noise, fragUV0 * glowNoiseTile).rgb, glowNoiseChannel), 0.0, 1.0);
        noise = mix(0.55, 1.15, n);
    }
    float a = clamp((shape * 0.85 + glowBaseOpacity) * noise, 0.0, 1.0);
    // a hot white core where the glow is strongest, the tint around it
    vec3 colour = mix(glowTint, vec3(1.0), 0.35 * shape * shape) * glowStrength;
    fragColor = vec4(colour * a, a * 0.3);
}
