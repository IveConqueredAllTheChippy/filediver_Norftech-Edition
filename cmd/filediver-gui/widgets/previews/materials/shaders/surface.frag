#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Surfaces, glass, lenses and effect sprites (FORK.md 163, surface_material.go). One shader with
// a mode per family. The rules were worked out from how the game's materials behave and written
// anew; lighting is the preview's own. Output is premultiplied while blending.

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec3 fragInstPosition;
in mat3 dbg_fragTBN;
in mat3 dbg_fragITBN;

// keep in step with the surfaceMode constants
const int MODE_TEXTURE = 0;  // colour picture x tint
const int MODE_COLOUR = 1;   // one colour, a second one on edges and in hollows
const int MODE_GLASS = 2;
const int MODE_CONCRETE = 3;
const int MODE_GLOW = 4;     // round glow without a picture
const int MODE_LENS = 5;     // sight glass with its reticle
const int MODE_LUT = 6;      // grey picture looked up in a colour strip
const int MODE_EYE = 7;
const int MODE_RIM = 8;      // glows at the silhouette
const int MODE_KIT = 9;      // three colours by the height of a surface picture, laid on from three sides

const int NORMAL_NONE = 0;
const int NORMAL_XY = 1;     // blue rebuilt
const int NORMAL_XYZ = 2;

uniform sampler2D surf_color;
uniform sampler2D surf_data;
uniform sampler2D surf_normal;
uniform sampler2D surf_emissive;
uniform sampler2DArray surf_layers;

uniform int surfMode;
uniform int surfNormalKind;
uniform int surfDataKind;    // 0 none, 1 "nar" (rg normal, b occlusion, a roughness)
uniform bool surfUnlit;
uniform bool surfDisplayColour; // the colour picture already holds display values
uniform int surfGrey;        // picture's colours, 1 one channel of it as grey, 2 only its shape
uniform vec4 surfChannel;
uniform int surfAlphaFrom;   // 0 opaque, 1 picture alpha, 2 the grey value, 3 alpha channel of the data picture
uniform float surfAlphaExp;
uniform vec4 surfTint;       // linear; a = overall opacity
uniform vec4 surfEdge;       // second colour; a = 1 when used
uniform vec3 surfEmissive;
uniform bool surfEmissiveMap;
uniform vec4 surfRough;      // roughness, metalness, their edge values
uniform vec4 surfParams;     // per mode
uniform vec4 surfParams2;
uniform vec2 surfTile;
uniform vec2 surfScroll;
uniform vec4 surfFlipbook;   // columns, rows, frames per second (0 = one still frame), still frame 0-1
uniform float time;
uniform bool surfOneSided;
uniform int surfBlend;       // 0 solid, 1 see-through, 2 added light

vec3 toDisplay(vec3 c) { return sqrt(max(c, vec3(0.0))); }

// one frame of a sprite sheet
vec2 frameUV(vec2 uv) {
    if (surfFlipbook.x * surfFlipbook.y <= 1.0) {
        return uv;
    }
    float n = surfFlipbook.x * surfFlipbook.y;
    float f = surfFlipbook.z > 0.0 ? mod(floor(time * surfFlipbook.z), n) : floor(surfFlipbook.w * (n - 1.0));
    return (fract(uv) + vec2(mod(f, surfFlipbook.x), floor(f / surfFlipbook.x))) / surfFlipbook.xy;
}

vec3 unpackNormal(vec4 t, int kind) {
    if (kind == NORMAL_NONE) {
        return vec3(0.0, 0.0, 1.0);
    }
    vec3 n = t.xyz * 2.0 - 1.0;
    if (kind == NORMAL_XY) {
        n.z = sqrt(max(0.0, 1.0 - dot(n.xy, n.xy)));
    }
    n.x = -n.x;
    return normalize(n);
}

// surfaceKit: the building kits have no layout of their own. A pattern and a surface picture (both
// rg normal, b occlusion or height, a height or roughness) are laid on along the world's axes.
// params: pattern tiling, surface tiling, surface layer, pattern strength in the colour;
// rough: roughness, its share from the pattern and from the surface; params2: the third colour.
void surfaceKit(out vec3 colour, out float roughness, out float ao, out vec3 n) {
    // back to the game's axes, z up
    vec3 p = vec3(fragInstPosition.x, -fragInstPosition.z, fragInstPosition.y);
    vec3 face = normalize(dbg_fragTBN[2]);
    face = vec3(face.x, -face.z, face.y);
    vec3 w = abs(face);
    w = pow(w / max(w.x, max(w.y, w.z)), vec3(128.0)); // by the largest first: 0.7^128 is almost nothing
    w /= dot(w, vec3(1.0));

    p *= vec3(1.0, -1.0, -1.0);
    vec3 a = p * surfParams.x, b = p * surfParams.y;
    vec4 px = texture(surf_data, a.yz), py = texture(surf_data, a.xz), pz = texture(surf_data, a.xy);
    vec4 sx = texture(surf_layers, vec3(b.yz, surfParams.z));
    vec4 sy = texture(surf_layers, vec3(b.xz, surfParams.z));
    vec4 sz = texture(surf_layers, vec3(b.xy, surfParams.z));
    vec4 pattern = px * w.x + py * w.y + pz * w.z;
    vec4 surface = sx * w.x + sy * w.y + sz * w.z;

    float height = surface.b * 2.0 - 1.0, grain = pattern.a * 2.0 - 1.0;
    colour = mix(surfTint.rgb, surfEdge.rgb, clamp(height, 0.0, 1.0));
    colour = mix(colour, surfParams2.rgb, clamp(-height, 0.0, 1.0));
    colour = clamp(colour + 0.25 * grain * surfParams.w, 0.0, 1.0);
    roughness = clamp(surfRough.x + grain * surfRough.y + (surface.a * 2.0 - 1.0) * surfRough.z, 0.0, 1.0);
    ao = pattern.b * pattern.b;

    // both pictures bend the face's own normal, each along the side it is laid on from
    vec2 tx = (px.rg + sx.rg) * 2.0 - 2.0, ty = (py.rg + sy.rg) * 2.0 - 2.0, tz = (pz.rg + sz.rg) * 2.0 - 2.0;
    vec3 bent = 2.0 * face + w.x * vec3(0.0, -tx.x, tx.y) + w.y * vec3(ty.x, 0.0, ty.y) + w.z * vec3(tz, 0.0);
    bent = normalize(bent);
    n = normalize(dbg_fragITBN * vec3(bent.x, bent.z, -bent.y));
}

void main() {
    // gl_FrontFacing is true on the back faces here: the game's winding is the other way
    if (surfOneSided && surfBlend != 0 && gl_FrontFacing) {
        discard; // as the game does; else glass draws twice, front and back wall
    }
    vec2 uv = fragUV0 * surfTile + surfScroll * time;
    vec2 cuv = frameUV(uv);
    vec4 data = texture(surf_data, uv);
    vec3 view = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 n = surfDataKind == 1 ? unpackNormal(data, NORMAL_XY) : unpackNormal(texture(surf_normal, cuv), surfNormalKind);
    float roughness = surfRough.x, metallic = surfRough.y, ao = 1.0, alpha = 1.0;
    vec3 colour = surfTint.rgb; // linear
    vec3 light = surfEmissive;
    if (surfDataKind == 1) {
        ao = data.b;
        roughness = data.a;
    }

    if (surfMode == MODE_TEXTURE || surfMode == MODE_LUT || surfMode == MODE_EYE) {
        vec4 t = texture(surf_color, cuv);
        if (surfDisplayColour) {
            t.rgb = pow(t.rgb, vec3(2.2));
        }
        float grey = clamp(dot(t, surfChannel), 0.0, 1.0);
        if (surfMode == MODE_EYE) {
            // white of the eye from the picture; the iris is grey and takes its colour from the strip
            vec3 iris = textureLod(surf_data, vec2(clamp(surfParams.y, 0.02, 0.98), 0.5), 0.0).rgb;
            vec3 white = t.rgb * (1.0 - t.a);
            vec3 part = t.rgb * t.a;
            colour = clamp(iris * part * surfParams.x + white, 0.0, 1.0);
        } else if (surfMode == MODE_LUT) {
            float x = clamp(pow(grey, surfParams.x), 0.5 / 256.0, 1.0 - 0.5 / 256.0);
            colour *= textureLod(surf_emissive, vec2(x, surfParams.y), 0.0).rgb;
        } else if (surfGrey == 1) {
            colour *= grey;
        } else if (surfGrey == 0) {
            colour *= t.rgb;
        }
        if (surfAlphaFrom == 1) {
            alpha = t.a;
        } else if (surfAlphaFrom == 2) {
            alpha = grey;
        } else if (surfAlphaFrom == 3) {
            alpha = data.a;
        }
        alpha = pow(clamp(alpha, 0.0, 1.0), surfAlphaExp) * surfTint.a;
        if (surfEmissiveMap && surfMode != MODE_LUT) {
            light *= texture(surf_emissive, uv).rgb;
        }
    } else if (surfMode == MODE_COLOUR) {
        if (surfEdge.a > 0.5) {
            float c = data.a * 2.0 - 1.0; // curvature: 0.5 is flat
            float edge = min(2.0 * c * c, 1.0);
            colour = mix(colour, surfEdge.rgb, edge);
            roughness = mix(roughness, surfRough.z, edge);
            metallic = mix(metallic, surfRough.w, min(4.0 * c * c, 1.0));
            ao = data.b * 0.4 + 0.6;
            n = unpackNormal(data, NORMAL_XY);
        }
        if (surfEmissiveMap) {
            light *= texture(surf_emissive, uv).rgb;
        }
        alpha = surfTint.a;
    } else if (surfMode == MODE_GLASS) {
        // params2.x: the viewer's glass setting; params: opacity, extra opacity from the picture, roughness, 1 when there is a picture
        float grime = 0.0, op = surfParams.x;
        if (surfParams.w > 0.5) {
            n = unpackNormal(data, NORMAL_XY);
            grime = data.a * surfParams.y;
            op = clamp(op * (data.b + 0.5), 0.0, 1.0);
            roughness = clamp(surfParams.z * (data.b + 0.5), 0.0, 1.0);
        }
        float edge = pow(1.0 - abs(dot(n, view)), 5.0) * 0.8 + 0.2;
        alpha = clamp((mix(edge, 1.0, op) * 0.5 + grime) * surfParams2.x, 0.0, 1.0);
        colour = clamp(colour + grime * surfEdge.rgb, 0.0, 1.0);
    } else if (surfMode == MODE_CONCRETE) {
        // params: roughness; edge = the second concrete colour; params2 = worn edge colour;
        // light = the colour that settles in hollows (dirt or paint)
        vec4 trim = texture(surf_normal, fragUV0); // rg normal, b hollows, a edges
        vec4 grain = texture(surf_data, uv);       // rg normal, b grain, a roughness
        float worn = clamp(clamp(trim.a - 0.45, 0.0, 1.0) * 2.0 - grain.b * 0.5, 0.0, 1.0);
        colour = mix(surfEdge.rgb, mix(colour, surfParams2.rgb, worn), grain.b);
        float settled = 0.5 * (clamp(0.65 - trim.b, 0.0, 1.0) + clamp(0.5 - grain.b, 0.0, 1.0));
        colour = mix(colour, light, settled);
        light = vec3(0.0);
        roughness = clamp(surfParams.x + (grain.a * 2.0 - 1.0) * 0.25 + settled, 0.05, 1.0);
        vec3 a = unpackNormal(trim, NORMAL_XY), b = unpackNormal(grain, NORMAL_XY);
        n = normalize(vec3(a.xy + b.xy, a.z));
    } else if (surfMode == MODE_GLOW) {
        // params: how fast the glow falls off, size of the solid middle; params2: width, height
        vec2 p = (fract(fragUV0) * 2.0 - 1.0) / max(surfParams2.xy, vec2(0.01));
        float d = clamp(length(p), 0.0, 1.0);
        float falloff = max(surfParams.x, 0.01);
        float x = max(d * (1.0 + surfParams.y) - surfParams.y, 0.0);
        float window = 1.0 - x * x * x * x;
        alpha = window * window / (1.0 + x * x * falloff * falloff) * surfTint.a;
    } else if (surfMode == MODE_LENS) {
        // params: glass opacity, reticle opacity, reticle size; edge = reticle light
        n = unpackNormal(texture(surf_normal, fragUV0), NORMAL_XY);
        alpha = clamp(surfParams.x * surfParams2.x, 0.0, 1.0);
        // the reticle hangs far away along the sight line: it shifts against the glass
        vec2 r = -view.xy / max(abs(view.z), 0.05) / max(surfParams.zw, vec2(0.001)) + 0.5;
        float mark = 0.0;
        if (r == clamp(r, 0.0, 1.0)) {
            mark = texture(surf_color, vec2(r.x, 1.0 - r.y)).r * surfParams.y;
        }
        vec3 dots = texture(surf_emissive, fragUV0).r * light;
        light = surfEdge.rgb * mark + dots;
    } else if (surfMode == MODE_RIM) {
        alpha = clamp(pow(1.0 - abs(view.z), surfParams.x) + surfParams.y, 0.0, 1.0) * surfTint.a;
    } else if (surfMode == MODE_KIT) {
        surfaceKit(colour, roughness, ao, n);
    }

    if (gl_FrontFacing) {
        n = -n;
    }
    if (surfBlend == 0 && surfAlphaFrom != 0 && alpha < 0.5) {
        discard;
    }
    vec3 shown;
    if (surfUnlit) {
        shown = toDisplay(colour);
    } else {
        shown = calculateLighting(vec4(toDisplay(clamp(colour, 0.0, 1.0)), 1.0), clamp(roughness, 0.05, 1.0),
            clamp(metallic, 0.0, 1.0), 0.0, clamp(ao, 0.0, 1.0), n, 1.0, 1.0).rgb;
    }
    // bright effects keep their hue instead of burning to white
    vec3 glow = toDisplay(light);
    float peak = max(glow.r, max(glow.g, glow.b));
    if (peak > 1.0) {
        glow /= mix(1.0, peak, 0.8);
    }
    if (surfBlend == 0) {
        fragColor = vec4(shown + glow, 1.0);
    } else if (surfBlend == 1) {
        // light the surface gives off is not dimmed by how see-through it is, on glass
        fragColor = surfMode == MODE_LENS ? vec4(shown * alpha + glow, alpha) : vec4((shown + glow) * alpha, alpha);
    } else {
        fragColor = vec4((shown + glow) * alpha, 0.0);
    }
}
