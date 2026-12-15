#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Last post pass (FORK.md 89): edge smoothing, then sharpening held inside the local
// minimum and maximum so it does not ring.
in vec2 screenUV;
out vec4 fragColor;

uniform sampler2D src;
uniform vec2 texel;
uniform float sharpen; // 0..1
uniform int smoothEdges;

#include "post_common.glsl"

vec3 at(vec2 o) {
    return texture(src, screenUV + o * texel).rgb;
}

void main() {
    vec3 c = at(vec2(0));
    vec3 n = at(vec2(0, 1));
    vec3 s = at(vec2(0, -1));
    vec3 e = at(vec2(1, 0));
    vec3 w = at(vec2(-1, 0));
    if (smoothEdges == 1) {
        // Edge smoothing: where brightness jumps, blur a little along the edge (at right
        // angles to the brightness gradient), more on stronger edges.
        float lc = luma(c), ln = luma(n), ls = luma(s), le = luma(e), lw = luma(w);
        float lmin = min(lc, min(min(ln, ls), min(le, lw)));
        float lmax = max(lc, max(max(ln, ls), max(le, lw)));
        float range = lmax - lmin;
        if (range > max(0.05, lmax * 0.12)) {
            vec2 g = vec2(le - lw, ln - ls);
            float gl = length(g);
            if (gl > 1e-4) {
                vec2 t = vec2(-g.y, g.x) / gl;
                vec3 nearC = 0.5 * (at(t * 0.75) + at(-t * 0.75));
                vec3 farC = 0.5 * (at(t * 1.75) + at(-t * 1.75));
                float k = clamp(range * 2.0, 0.0, 1.0);
                c = mix(c, nearC * 0.6 + farC * 0.4, 0.65 * k);
            }
        }
    }
    if (sharpen > 0.0) {
        vec3 blur = (n + s + e + w) * 0.25;
        vec3 lo = min(c, min(min(n, s), min(e, w)));
        vec3 hi = max(c, max(max(n, s), max(e, w)));
        c = clamp(c + (c - blur) * sharpen * 1.5, lo, hi);
    }
    fragColor = vec4(c, 1.0);
}
