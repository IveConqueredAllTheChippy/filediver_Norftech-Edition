// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Shared helpers of the post-processing passes (FORK.md 92). Included, so no version line.

// viewPos rebuilds the view-space position of a pixel from its depth (0..1) and the
// scene's perspective projection (column-major, as uploaded).
vec3 viewPos(vec2 uv, float depth, mat4 proj) {
    float ndcZ = depth * 2.0 - 1.0;
    float z = proj[3][2] / (-ndcZ - proj[2][2]);
    vec2 ndc = uv * 2.0 - 1.0;
    return vec3(ndc.x * -z / proj[0][0], ndc.y * -z / proj[1][1], z);
}

float luma(vec3 c) {
    return dot(c, vec3(0.2126, 0.7152, 0.0722));
}
