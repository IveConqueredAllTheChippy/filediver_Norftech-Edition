#version 430 core
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Looks of Helldivers 2's effect materials (FORK.md 181); the families are listed in
// effect_look.go. Everything blends the same way: colour already multiplied by opacity,
// and light that is added (opacity 0).
in vec2 fragUV;
in vec4 fragColor;
flat in vec4 fragLife;
in vec3 fragPosition;
in vec3 fragSide;
in vec3 fragUp;
in vec3 fragNormal;

uniform int kind;
uniform bool isModel;
uniform bool additive;
uniform bool animated;
uniform bool looping;
uniform vec2 atlas;
uniform sampler2D tex0;
uniform sampler2D tex1;
uniform sampler2D tex2;
uniform sampler2D tex3;
uniform bvec4 hasTexture;
uniform bvec4 isColorMap;

uniform vec4 alphaCurve;       // exponent, multiplier
uniform vec4 lifeCurve;        // exponent
uniform vec4 softness;         // metres over which things fade into the ground
uniform vec4 emission;         // multiplier, exponent, exponent of the ramp, base
uniform vec4 tint;
uniform vec4 tint2;
uniform vec4 glow;             // falloff, exponent and multiplier of the core, hole
uniform vec4 smokeColor;
uniform vec4 smokeColor2;      // w: use both
uniform vec4 scatter;          // w: strength
uniform vec4 normals;          // strength, lowest ambient occlusion
uniform vec4 useParticleColor;
uniform vec4 erosion;          // on, softness, multiplier
uniform vec4 shine;            // specular, roughness
uniform vec4 rim;              // w: exponent
uniform vec4 grey;             // the texture holds no colours
uniform vec4 channel;
uniform vec4 cutoff;           // value, over life, from, to
uniform vec4 burn;             // w: intensity
uniform vec4 scroll;
uniform vec4 noise1, noise1Channel, noise1Curve; // tiles, speed; -; exponent, multiplier
uniform vec4 noise2, noise2Channel, noise2Curve;
uniform vec4 bend, bendAmount;
uniform vec4 plainColor;
uniform vec4 maskChannel, mask; // on, radius, falloff, inner radius
uniform vec4 core;              // 1 beam, 2 thruster; thinness, exponent, fades at the ends

uniform vec3 eye;
uniform float exposure;
uniform float seconds;
uniform bool ground;
uniform vec3 sunDirection;
uniform vec3 sunColor;
uniform vec3 ambient;
uniform int numLights;
uniform vec4 lightPosition[16]; // w: range
uniform vec4 lightColor[16];

uniform sampler2D behind;       // the picture so far, for heat haze
uniform vec4 strength;

out vec4 outColor;

vec3 linear(vec3 c) { return pow(max(c, 0.0), vec3(2.2)); }

float tile(out float next, out float blend) {
    float count = atlas.x * atlas.y;
    blend = 0.0;
    if (count <= 1.0) {
        next = 0.0;
        return 0.0;
    }
    float f;
    if (animated) {
        f = pow(clamp(fragLife.x, 0.0, 1.0), lifeCurve.x) * (count - 0.001);
        blend = fract(f);
    } else if (looping) {
        f = fragLife.z * 24.0;
        blend = fract(f);
    } else {
        f = fragLife.y;
    }
    f = floor(f);
    next = looping ? mod(f + 1.0, count) : min(f + 1.0, count - 1.0);
    return mod(f, count);
}

vec4 fromAtlas(sampler2D s, vec2 uv) {
    float next, blend;
    float now = tile(next, blend);
    if (atlas.x * atlas.y <= 1.0) {
        return texture(s, uv);
    }
    vec2 dx = dFdx(uv) / atlas, dy = dFdy(uv) / atlas;
    vec2 inside = clamp(uv, 0.002, 0.998);
    vec4 c = textureGrad(s, (vec2(mod(now, atlas.x), floor(now / atlas.x)) + inside) / atlas, dx, dy);
    if (blend > 0.0) {
        c = mix(c, textureGrad(s, (vec2(mod(next, atlas.x), floor(next / atlas.x)) + inside) / atlas, dx, dy), blend);
    }
    return c;
}

// The game's glow values run from 1 to 100,000. This squeezes them into what a screen shows.
float squeeze(float x) { return log2(1.0 + max(x, 0.0) * 0.6 * exposure) * 0.4; }

vec3 glowing(vec3 hue, float amount) {
    float top = max(max(hue.r, hue.g), max(hue.b, 1e-6));
    return hue / top * squeeze(top * amount);
}

vec3 worldNormal(vec2 xy, float amount) {
    xy *= amount;
    vec3 n = normalize(fragNormal);
    if (isModel) {
        vec3 dp1 = dFdx(fragPosition), dp2 = dFdy(fragPosition);
        vec2 d1 = dFdx(fragUV), d2 = dFdy(fragUV);
        vec3 p1 = cross(dp2, n), p2 = cross(n, dp1);
        vec3 t = p1 * d1.x + p2 * d2.x, b = p1 * d1.y + p2 * d2.y;
        float size = inversesqrt(max(max(dot(t, t), dot(b, b)), 1e-20));
        if (!gl_FrontFacing) n = -n;
        return normalize(t * size * xy.x + b * size * xy.y + n * sqrt(max(1.0 - dot(xy, xy), 0.05)));
    }
    if (dot(n, eye - fragPosition) < 0.0) n = -n;
    return normalize(normalize(fragSide) * xy.x + normalize(fragUp) * xy.y + n * sqrt(max(1.0 - dot(xy, xy), 0.05)));
}

// soft: how far light wraps around, as it does in smoke
vec3 lit(vec3 n, float soft) {
    vec3 sum = ambient * (0.7 + 0.3 * n.z);
    sum += sunColor * max((dot(n, sunDirection) + soft) / (1.0 + soft), 0.0);
    for (int i = 0; i < numLights; i++) {
        vec3 to = lightPosition[i].xyz - fragPosition;
        float d = length(to);
        float fade = clamp(1.0 - d / lightPosition[i].w, 0.0, 1.0);
        float facing = max((dot(n, to / max(d, 1e-4)) + soft) / (1.0 + soft), 0.0);
        sum += lightColor[i].rgb * fade * fade * facing;
    }
    return sum;
}

float highlight(vec3 n) {
    vec3 h = normalize(sunDirection + normalize(eye - fragPosition));
    float rough = clamp(shine.y, 0.05, 1.0);
    return shine.x * pow(max(dot(n, h), 0.0), 2.0 / (rough * rough)) * mix(3.0, 0.1, rough);
}

// fades what is about to go into the ground
float aboveGround() {
    if (!ground || kind == 8) return 1.0;
    float over = softness.x;
    if (!isModel) { // a big cloud needs more than the game's few centimetres to hide its cut
        float size = length(dFdy(fragPosition)) / max(length(dFdy(fragUV)), 1e-6);
        over = max(over, min(size * 0.12, 3.0));
    }
    vec3 view = normalize(fragPosition - eye);
    if (view.z > -1e-3) return clamp(fragPosition.z / over + 1.0, 0.0, 1.0);
    return clamp(fragPosition.z / -view.z / over, 0.0, 1.0);
}

float pick(vec4 c, vec4 which) { return clamp(dot(c, which), 0.0, 1.0); }

void main() {
    float alpha = clamp(fragColor.a, 0.0, 1.0);
    vec3 particle = max(fragColor.rgb, 0.0);
    float soft = aboveGround();
    vec3 surface = vec3(0.0), light = vec3(0.0);
    float opacity = 0.0;

    if (kind == 0) { // glow
        float r = length(fragUV * 2.0 - 1.0);
        float d = clamp(1.0 - r, 0.0, 1.0);
        float shape = pow(d, max(glow.x, 0.1));
        shape += pow(d, max(glow.x, 0.1) * 3.0) * glow.z;
        if (glow.w > 0.0) shape *= smoothstep(0.0, glow.w, r);
        light = glowing(particle, emission.x * shape * alpha);
    } else if (kind == 1) { // smoke and explosions
        vec4 t = fromAtlas(tex0, fragUV);
        opacity = clamp(pow(max(t.a - 0.02, 0.0) / 0.98, alphaCurve.x) * alphaCurve.y, 0.0, 1.0) * alpha * soft;
        vec3 n = worldNormal(t.rg * 2.0 - 1.0, normals.x);
        float ao = mix(normals.y, 1.0, t.b);
        vec3 base = smokeColor.rgb;
        if (useParticleColor.x > 0.5) {
            base *= particle;
        } else { // red: heat, green: second colour, blue: brightness
            if (smokeColor2.w > 0.5) base = mix(base, smokeColor2.rgb, clamp(particle.g, 0.0, 1.0));
            base *= particle.b;
        }
        surface = base * lit(n, 0.35) * clamp(ao, 0.0, 1.0) + scatter.rgb * scatter.w * (ambient + sunColor * 0.5) * particle.b * 0.5;
        if (hasTexture.y && hasTexture.z) {
            float heat = fromAtlas(tex1, fragUV).r;
            vec3 ramp = linear(texture(tex2, vec2(clamp(pow(heat, emission.z), 0.004, 0.996), 0.5)).rgb);
            light = glowing(ramp * tint.rgb, emission.x * pow(heat, max(emission.y, 0.1)) * particle.r) * opacity;
        }
        light += glowing(base, emission.w) * opacity * step(1e-4, emission.w);
    } else if (kind == 2) { // fire
        float heat = fromAtlas(tex1, fragUV).r;
        vec3 ramp = linear(texture(tex2, vec2(clamp(pow(heat, emission.z), 0.004, 0.996), 0.5)).rgb);
        float shape = clamp(pow(heat, max(alphaCurve.x, 0.1)) * alphaCurve.y, 0.0, 1.0);
        light = glowing(ramp * tint.rgb * particle, emission.x * pow(heat, max(emission.y, 0.1))) * shape * alpha * soft;
    } else if (kind == 3) { // normal and opacity in one texture
        vec4 t = fromAtlas(tex0, fragUV);
        float a = pick(t, channel);
        if (erosion.x > 0.5) {
            a = smoothstep(0.0, erosion.y, a - (1.0 - alpha) * (1.0 - erosion.y * 0.5)) * min(alpha * 4.0, 1.0);
        } else {
            a = pow(a, alphaCurve.x) * alphaCurve.y * alpha;
        }
        opacity = clamp(a, 0.0, 1.0) * soft;
        if (additive == false && opacity < 0.002) discard;
        vec3 n = worldNormal(t.rg * 2.0 - 1.0, normals.x);
        vec3 base = tint.rgb * particle;
        if (channel.a > 0.5) base *= 0.5 + t.b;
        surface = base * lit(n, 0.3) + highlight(n) * sunColor;
        light = glowing(base, emission.x) * opacity * step(1e-4, emission.x);
    } else if (kind == 4 || kind == 5) { // colour texture
        vec2 uv = fragUV;
        if (scroll.x > 0.5) uv = uv * noise1.xy + noise1.zw * seconds;
        vec4 t = fromAtlas(tex0, uv);
        float a = t.a;
        vec3 c;
        if (grey.x > 0.5) {
            float g = dot(channel, vec4(1.0)) > 0.0 ? pick(t, channel) : max(t.r, max(t.g, t.b));
            a = max(g - 0.02, 0.0) / 0.98; // black is rarely quite black, and low exponents show it
            c = hasTexture.z ? linear(texture(tex2, vec2(clamp(pow(g, max(emission.z, 0.1)), 0.004, 0.996), 0.5)).rgb) : vec3(1.0);
        } else {
            c = isColorMap.x ? linear(t.rgb) : t.rgb;
            if (hasTexture.z) c = linear(texture(tex2, vec2(clamp(t.r, 0.004, 0.996), 0.5)).rgb);
        }
        if (erosion.x > 0.5) {
            a = max(a - (1.0 - alpha), 0.0); // fades from the thin parts inwards
            a = clamp(pow(a, alphaCurve.x) * alphaCurve.y, 0.0, 1.0) * soft;
        } else {
            a = clamp(pow(a, alphaCurve.x) * alphaCurve.y, 0.0, 1.0) * alpha * soft;
        }
        c *= tint.rgb * particle;
        if (kind == 5) {
            light = glowing(c, emission.x) * a;
            if (!additive) opacity = a;
        } else {
            opacity = a;
            vec3 n = hasTexture.y ? worldNormal(fromAtlas(tex1, fragUV).rg * 2.0 - 1.0, normals.x) : worldNormal((fragUV * 2.0 - 1.0) * vec2(0.6, -0.6), 1.0);
            surface = c * lit(n, 0.5);
            light = glowing(c, emission.x) * a * step(1e-4, emission.x);
        }
    } else if (kind == 6) { // solid
        vec4 t = hasTexture.x ? fromAtlas(tex0, fragUV) : vec4(0.45, 0.42, 0.4, 1.0); // about as bright as stone
        float limit = cutoff.x;
        if (cutoff.y > 0.5) limit = max(limit, mix(cutoff.z, cutoff.w, fragLife.x));
        if (limit >= 0.0 && t.a < limit || alpha < 0.02) discard;
        vec3 base = (isColorMap.x ? linear(t.rgb) : t.rgb) * tint.rgb * particle;
        vec3 n = hasTexture.y ? worldNormal(fromAtlas(tex1, fragUV).rg * 2.0 - 1.0, normals.x) : worldNormal(vec2(0.0), 1.0);
        opacity = 1.0;
        surface = base * lit(n, 0.1) + highlight(n) * sunColor;
        float amount = emission.z > 0.5 ? emission.x * t.a : emission.x;
        light = glowing(base, amount) * step(1e-4, amount);
        if (burn.w > 0.0) light += glowing(burn.rgb, burn.w * (1.0 - smoothstep(limit, limit + 0.15, t.a)));
    } else if (kind == 7) { // moving noise
        vec2 uv = fragUV;
        vec2 bent = uv;
        if (hasTexture.z) bent += (texture(tex2, uv * bend.xy + bend.zw * seconds + fragLife.w * 0.37).rg - 0.5) * 2.0 * bendAmount.xy;
        float a = 1.0, b = 1.0;
        if (hasTexture.x) a = pow(pick(texture(tex0, bent * noise1.xy + noise1.zw * seconds + fragLife.w * 0.13), noise1Channel), noise1Curve.x) * noise1Curve.y;
        if (hasTexture.y) b = pow(pick(texture(tex1, bent * noise2.xy + noise2.zw * seconds), noise2Channel), noise2Curve.x) * noise2Curve.y;
        float shape = hasTexture.x && hasTexture.y ? a * b * 2.0 : a * b;
        if (hasTexture.w) shape *= pick(fromAtlas(tex3, uv), maskChannel);
        float r = length(uv * 2.0 - 1.0);
        if (mask.x > 0.5) shape *= clamp(pow(clamp(1.0 - r * r / max(mask.y * mask.y, 0.01), 0.0, 1.0), clamp(mask.z, 0.1, 8.0)), 0.0, 1.0);
        if (mask.w > 0.0) shape *= smoothstep(mask.w * 0.6, mask.w, r);
        if (core.x > 1.5) { // thruster: hot at the root, thin at the end
            float along = clamp(uv.y, 0.0, 1.0);
            float facing = abs(dot(normalize(fragNormal), normalize(eye - fragPosition)));
            shape = clamp(shape * 1.5 + (1.0 - along) * 0.6, 0.0, 1.5) * pow(1.0 - along, core.z) * pow(facing, 1.2);
        } else if (core.x > 0.5) { // beam: bright in the middle
            float wobble = (a - 0.5) * 0.25 * (hasTexture.x ? 1.0 : 0.0);
            float across = clamp(1.0 - abs(uv.x * 2.0 - 1.0 + wobble), 0.0, 1.0);
            shape = pow(across, clamp(core.y * 0.4, 1.0, 12.0)) * (0.35 + shape) + pow(across, 2.0) * shape * 0.2;
            if (core.w > 0.5) shape *= smoothstep(0.0, 0.08, uv.y) * smoothstep(0.0, 0.08, 1.0 - uv.y);
        } else if (!isModel && !hasTexture.w && mask.x < 0.5) {
            shape *= smoothstep(1.0, 0.6, r); // never show the sprite's border
        }
        vec3 c = mix(tint.rgb, tint2.rgb, fragLife.x) * (plainColor.x > 0.5 ? vec3(1.0) : particle);
        if (additive) {
            // a glow squeezed into the screen's range loses its shape, so it gets it twice
            light = glowing(c, emission.x * shape * alphaCurve.y) * clamp(shape * 1.5, 0.0, 1.0) * alpha * soft;
        } else {
            opacity = clamp(shape * alphaCurve.y, 0.0, 1.0) * alpha * soft;
            surface = c * lit(worldNormal(vec2(0.0), 1.0), 0.5);
        }
    } else if (kind == 8) { // paint on the ground
        vec4 t = hasTexture.x ? fromAtlas(tex0, fragUV) : vec4(1.0);
        vec4 m = hasTexture.y ? fromAtlas(tex1, fragUV) : vec4(0.5, 0.5, 1.0, 1.0);
        float a = hasTexture.x ? t.a : m.a >= 0.999 ? m.b : m.a;
        if (hasTexture.z) a *= fromAtlas(tex2, fragUV).r;
        a = clamp(a * max(erosion.z, 1.0), 0.0, 1.0);
        opacity = smoothstep(0.0, erosion.y, a - (1.0 - alpha) * 0.98) * min(alpha * 4.0, 1.0);
        vec3 base = linear(t.rgb) * tint.rgb * particle;
        vec3 n = worldNormal(m.rg * 2.0 - 1.0, normals.x * 0.4);
        surface = base * lit(n, 0.1) + highlight(n) * sunColor;
        light = glowing(emission.rgb * a, emission.w) * opacity * step(1e-4, emission.w);
    } else if (kind == 9) { // heat haze
        vec2 bendBy = hasTexture.x ? fromAtlas(tex0, fragUV).rg * 2.0 - 1.0 : vec2(0.0);
        float amount = clamp(alpha, 0.0, 1.0) * smoothstep(1.0, 0.5, length(fragUV * 2.0 - 1.0)) * soft;
        vec2 at = gl_FragCoord.xy / vec2(textureSize(behind, 0));
        surface = textureLod(behind, clamp(at + bendBy * strength.x * amount * 0.06, 0.001, 0.999), 0.0).rgb;
        opacity = smoothstep(0.0, 0.1, amount);
    } else { // animated model
        vec3 n = normalize(fragNormal);
        if (!gl_FrontFacing) n = -n;
        float edge = pow(1.0 - abs(dot(n, normalize(eye - fragPosition))), max(rim.w, 0.2));
        vec3 base = mix(tint.rgb, rim.rgb, clamp(edge, 0.0, 1.0)) * particle;
        opacity = 1.0;
        if (alpha < 0.02) discard;
        surface = base * lit(n, 0.3) + highlight(n) * sunColor;
        light = glowing(base, emission.x) * step(1e-4, emission.x);
    }
    outColor = vec4(surface * opacity + light, additive ? 0.0 : opacity);
}
