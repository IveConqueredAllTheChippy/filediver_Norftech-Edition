#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Eyes (FORK.md 272, head_material.go), base shader eye_human_simple.
//   base      rgb the white and a grey iris, a = where the iris is
//   eye_lut   iris colours side by side; iris_color_picker says where to read
//   normal    ordinary normal picture

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;

uniform sampler2D base;
uniform sampler2D eye_lut;
uniform sampler2D normal;

// names as in the material files
layout(shared, binding = 0) uniform EyeSettingsBlock {
    float color_intensity;
    float iris_color_picker;
};

void main() {
    vec4 eye = texture(base, fragUV0);
    vec2 half_texel = 0.5 / vec2(textureSize(eye_lut, 0));
    vec2 pick = vec2((fragUV0.x + iris_color_picker) * 0.6, fragUV0.y * 5.0 - 2.5);
    vec3 iris = textureLod(eye_lut, clamp(pick, half_texel, 1.0 - half_texel), 0.0).rgb;

    vec3 grey = sRGBToIntensity(eye.rgb);
    vec3 color = clamp(sRGBToIntensity(iris) * grey * eye.a * color_intensity + grey * (1.0 - eye.a), 0.0, 1.0);

    vec3 n = texture(normal, fragUV0).xyz * 2.0 - 1.0;
    n = normalize(vec3(-n.x, n.y, max(n.z, 0.01)));

    // mirror smooth and wet: drawn with the clear coat, whose lights have a size
    fragColor = calculateCoatedLighting(vec4(sRGBFromIntensity(color), 1.0), 0.045, 0.0, 0.04, vec3(1.0), 1.0, n, 1.0, 0.045, vec3(0.0, 0.0, 1.0), 1.0, 1.0);
}
