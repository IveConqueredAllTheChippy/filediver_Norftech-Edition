#version 430 core

#include "utils.frag"
#include "lighting.frag"

out vec4 fragColor;

in vec2 fragUV0;
in vec2 fragUV1;
in vec2 fragUV2;

uniform sampler2D decal_sheet;
uniform sampler2DArray composite_array;
uniform sampler2DArray customization_camo_tiler_array;
uniform sampler2DArray customization_material_detail_tiler_array;
uniform sampler2D pattern_lut;
uniform sampler2D base_data;
uniform sampler2D material_lut;
uniform sampler2DArray pattern_masks_array;
uniform sampler2DArray id_masks_array;
uniform sampler2D cape_lut;
uniform sampler2D cape_gradient;
uniform sampler2D ibl_iridescence_generic_lut; // fork (FORK.md 270): the game's rainbow, 1x1 when missing

layout(shared, binding = 0) uniform LutSettingsBlock {
    uint seed;
    bool use_decals;
    bool transparent_lut;
    float damage_mask_selector;
    float detail_tile_factor_mult;
    float decal_id;
    float decal_id_offset_x;
    float decal_id_offset_y;
    float decal_size_x;
    float decal_size_y;
    float decal_lut_id;
    float decal_lut_size_x;
    float decal_lut_size_y;
    float decal_normal_intentity;
    float decal_normal_offset;
    vec2 decal_scalarfield_end;
    float decal_alpha_offset;
    float decal_alpha_sharpness;
    float decal_channel_selection;
    float use_decal_rgb_channels;
    float underlying_normal_behind_decal_opacity;
    // fork: capes. The id mask is the kit's decal_scalar_fields: R/G/B pick LUT rows 1-3
    // over the base row 0, A is the cape outline, back faces (the inside) use row 4.
    // gl_FrontFacing is true on the back faces here: the game's winding is the other way
    // round to GL's (see speedtree.frag and bugs.frag, which flip their normals on it too).
    bool cape_mask;
};

vec3 rowColors[8] = {
    {0, 0, 0},
    {1, 0, 0},
    {0, 1, 0},
    {0, 0, 1},
    {1, 1, 0},
    {1, 0, 1},
    {0, 1, 1},
    {1, 1, 1},
};

// fork (FORK.md 270): slopes of a two-channel normal, turned the same way as the base normal.
vec2 previewSlopes(vec2 xy) {
    vec2 n = xy * 2.0 - 1.0;
    vec2 sq = n * n;
    float z2 = max(max(sq.x, sq.y) * 0.000061, 1.0 - sq.x - sq.y);
    return vec2(-n.x, n.y) * inversesqrt(max(z2, 1e-6));
}

// fork (FORK.md 270): how the armour table steers a value by the fine layer (blue, alpha) and
// the edges of the piece, all around 0. Edges make the first two weights grow.
float tableSignal(vec4 weights, vec3 signals) {
    float grow = 1.0 + 4.0 * max(signals.z * weights.z, 0.0);
    return clamp(weights.w + dot(weights.xy, signals.xy) * grow + weights.z * signals.z, 0.0, 1.0);
}

uint getCapeLutRow() {
    vec4 m = texture(id_masks_array, vec3(fragUV0, 0.0));
    if (m.a < 0.5) {
        discard;
    }
    uint row = 0;
    if (m.r >= 0.5) row = 1;
    if (m.g >= 0.5) row = 2;
    if (m.b >= 0.5) row = 3;
    if (gl_FrontFacing) row = 4; // back face: the inside of the cape (see cape_mask)
    return min(row, uint(textureSize(material_lut, 0).y - 1));
}

// fork: cape emblems. The kit's cape_lut has a row per colour region (the material_lut row the
// id mask picks, 0-4; a short cape_lut, 1-4 rows, leaves the higher regions plain) with four
// emblem layers in columns 4-6, 7-9, 10-12 and 13-15.
//   a = where on the cape (decal UV set): centre xy, size zw
//   b = which part of decal_sheet (the shared emblem atlas): centre xy in -1..1, rotation z
//       (radians), zoom w (a negative zoom turns the emblem a quarter turn)
//   c = y: 0 = layer off, a negative value mirrors the emblem
// (checked against the wiki's renders: the unused "skull slot" many capes carry has c.y 0 and
// does not show in game, e.g. United in Equality, Agent of Oblivion, Reckoning's Cheer).
// Maths after the cape layer of the fork's Blender cape shader (create_cape_layer), which
// draws layer 1 only. Unused layers keep the template placement (centre 0,0, size 1x1),
// which would print the whole atlas over a quarter of the cape: they are skipped.
vec4 capeEmblemLayer(uint row, int col) {
    vec4 a = texelFetch(cape_lut, ivec2(col, row), 0);
    vec4 b = texelFetch(cape_lut, ivec2(col + 1, row), 0);
    vec4 c = texelFetch(cape_lut, ivec2(col + 2, row), 0);
    if (a.z >= 1.0 && a.w >= 1.0) {
        return vec4(0.0);
    }
    if (c.y == 0.0) {
        return vec4(0.0);
    }
    vec2 size = max(a.zw, vec2(0.0001));
    // 0..1 inside the placement box
    vec2 box = (fragUV2 - (a.xy - a.zw * 0.5)) / size;
    float s = sin(b.z);
    float co = cos(b.z);
    vec2 centred = (box - 0.5) * a.zw;
    vec2 turned = vec2(dot(centred, vec2(co, s)), dot(centred, vec2(-s, co))) / size;
    if (abs(turned.x) >= 0.5 || abs(turned.y) >= 0.5) {
        return vec4(0.0);
    }
    vec2 m = (box * 2.0 - 1.0) * a.zw;
    vec2 r = vec2(dot(m, vec2(co, s)), dot(m, vec2(-s, co)));
    if (b.w < 0.0) {
        r = vec2(-r.y, r.x);
    }
    r /= max(abs(b.w), 0.0001);
    if (c.y < 0.0) {
        r.x = -r.x;
    }
    vec2 atlas = (b.xy + r) * 0.5;
    if (abs(atlas.x) >= 0.5 || abs(atlas.y) >= 0.5) {
        return vec4(0.0);
    }
    vec4 emblem = texture(decal_sheet, atlas + 0.5);
    // the game cuts emblems at half alpha; a narrow ramp keeps the edge from stair-stepping
    float alpha = smoothstep(0.45, 0.55, emblem.a);
    return vec4(emblem.rgb, alpha);
}


// fork: cape gradient. Column 3 of the region's cape_lut row is a tint colour (rgb) and a
// strength (w): the region blends towards the tint by cape_gradient (bright at the top of the
// cape, dark at the bottom), or by its inverse when w is negative. Checked against the wiki's
// renders: United in Equality (black to purple at the top), Eternal Corona (gold stripe going
// dark brown at the bottom).
vec3 applyCapeGradient(vec3 color, uint region) {
    if (region >= uint(textureSize(cape_lut, 0).y)) {
        return color;
    }
    vec4 tint = texelFetch(cape_lut, ivec2(3, region), 0);
    if (tint.w == 0.0) {
        return color;
    }
    float g = texture(cape_gradient, fragUV0).r;
    float k = tint.w > 0.0 ? g * tint.w : (1.0 - g) * -tint.w;
    return mix(color, tint.rgb, clamp(k, 0.0, 1.0));
}

vec3 applyCapeEmblems(vec3 color, uint row) {
    // no emblems without a real atlas (some kits point at a 1x1 or 4x4 placeholder)
    if (textureSize(decal_sheet, 0).x < 64 || row >= uint(textureSize(cape_lut, 0).y)) {
        return color;
    }
    for (int layer = 0; layer < 4; layer++) {
        vec4 emblem = capeEmblemLayer(row, 4 + layer * 3);
        color = mix(color, emblem.rgb, emblem.a);
    }
    return color;
}

uint getMaterialLutRow() {
    if (cape_mask) {
        return getCapeLutRow();
    }
    mat4 identity = mat4(1.0);
    uint id_masks_len = textureSize(id_masks_array, 0).z;
    uint id_mask_layer = 0;
    uint material_lut_row = 0;
    while(id_mask_layer < id_masks_len) {
        vec4 id_mask_sample = texture(id_masks_array, vec3(fragUV0, float(id_mask_layer)));
        uint row_base = id_mask_layer * 4;
        uint channel = 0;
        if (transparent_lut && id_mask_layer == 1 && id_mask_sample.w > 0.5) {
            discard;
        }
        while(channel < 4) {
            if (dot(id_mask_sample, identity[channel]) >= 0.496) {
                material_lut_row = row_base + channel;
                break;
            }
            channel = channel + 1;
        }

        id_mask_layer = id_mask_layer + 1;
    }
    return material_lut_row;
}

void main() {
    vec4 base_data_sample = texture(base_data, fragUV0);
    vec3 normal = vec3(base_data_sample.xy * 2.0 - 1.0, 0);
    normal.z = reconstructNormalZ(normal.xy);
    normal.x = -normal.x;
    vec3 normal_modified = normal;
    float ao = 1 - (base_data_sample.z * 0.4 + 0.6);
    float base_data_roughness = base_data_sample.w;

    uint material_lut_row = getMaterialLutRow();
    if (cape_mask) {
        // fork: capes use column 0 of their LUT row as the colour (display values, as the
        // game's cape mod guides use it); the armour detail/camo path darkened them to brown.
        vec4 cape_color = vec4(texelFetch(material_lut, ivec2(0, material_lut_row), 0).rgb, 1.0);
        if (textureSize(cape_lut, 0).x >= 16) {
            cape_color.rgb = applyCapeGradient(cape_color.rgb, material_lut_row);
        }
        if (!gl_FrontFacing && textureSize(cape_lut, 0).x >= 16) {
            // emblems on the outside only (see cape_mask for why this is !gl_FrontFacing)
            cape_color.rgb = applyCapeEmblems(cape_color.rgb, material_lut_row);
        }
        float cape_roughness = clamp(texelFetch(material_lut, ivec2(10, material_lut_row), 0).x, 0.35, 1.0);
        fragColor = calculateLighting(cape_color, cape_roughness, 0.0, 0.0, base_data_sample.z, normal, 1.0, 1.0);
        return;
    }

    vec4 base_color = texelFetch(material_lut, ivec2(0, material_lut_row), 0);
    vec4 detail_layer = texelFetch(material_lut, ivec2(1, material_lut_row), 0);
    vec4 lut_2 = texelFetch(material_lut, ivec2(2, material_lut_row), 0);
    vec4 lut_3 = texelFetch(material_lut, ivec2(3, material_lut_row), 0);
    vec4 lut_4 = texelFetch(material_lut, ivec2(4, material_lut_row), 0);
    vec4 lut_5 = texelFetch(material_lut, ivec2(5, material_lut_row), 0);
    vec4 lut_6 = texelFetch(material_lut, ivec2(6, material_lut_row), 0);
    vec4 metallic_detail_controls = texelFetch(material_lut, ivec2(7, material_lut_row), 0);
    vec4 specular_detail_controls = texelFetch(material_lut, ivec2(8, material_lut_row), 0);
    vec4 lut_10 = texelFetch(material_lut, ivec2(10, material_lut_row), 0);
    vec4 lut_11 = texelFetch(material_lut, ivec2(11, material_lut_row), 0);
    float roughness = lut_10.x;
    vec4 camo_controls = texelFetch(material_lut, ivec2(21, material_lut_row), 0);
    vec4 detail_tiling = texelFetch(material_lut, ivec2(22, material_lut_row), 0);

    // overwritten by composite_array, if used
    vec4 material_detailing_xy = vec4(0);

    vec4 material_detailing_zw = vec4(0);
    vec4 material_detail_sample = vec4(0);

    uvec2 random_detail_offset = uvec2(seed, seed >> 9);
    uvec2 bitmask = (((uvec2(1) << uvec2(23)) - uvec2(1)) << uvec2(0)) & 0xffffffff;
    random_detail_offset = (random_detail_offset & bitmask.xy) | (uvec2(0x3f800000) & ~bitmask.xy);
    vec2 detail_offset = uintBitsToFloat(random_detail_offset) - 1;

    uint material_detail_len = textureSize(customization_material_detail_tiler_array, 0).z;
    if (base_color.w <= 3.0) {
        float detail_scaling = detail_tiling.x * detail_tile_factor_mult;
        vec3 detail_uvs = vec3(fragUV1 * detail_scaling + detail_offset, float(uint(detail_layer.x) % material_detail_len));
        material_detail_sample = texture(customization_material_detail_tiler_array, detail_uvs) - 0.5;
        material_detailing_xy.xy = material_detail_sample.zw;
        material_detailing_zw.xy = material_detail_sample.xy * vec2(-1, 1);
    }

    // fork (FORK.md 270): clear coat, a thin glossy layer over the paint (surface kinds 2, 3 and
    // 4; mostly helmet visors). It has a roughness and fine bumps of its own; upstream mixed
    // those bumps into the paint below and drew no coat.
    float coat = 0.0;
    float coat_roughness = 0.0;
    vec2 coat_slopes = vec2(0.0);
    if (base_color.w >= 2.0 && lut_10.z > 0.0) {
        vec3 detail_uvs_2 = vec3(detail_tiling.x * detail_tile_factor_mult * fragUV1 + detail_offset, float(uint(lut_10.y) % material_detail_len));
        vec4 coat_sample = texture(customization_material_detail_tiler_array, detail_uvs_2);
        coat = clamp(lut_10.z, 0.0, 1.0);
        coat_slopes = previewSlopes(coat_sample.xy) * lut_10.w;
        coat_roughness = clamp(lut_11.w + dot(lut_11.xyz, vec3(coat_sample.zw - 0.5, clamp(base_data_roughness - 0.5, 0.0, 1.0))), 0.0, 1.0);
    }
    vec2 fine_slopes = vec2(0.0);

    if (base_color.w == 4.0) {
        vec3 composite_uvs = vec3(detail_tiling.x * detail_tile_factor_mult * 4.0 * fragUV1, float(uint(detail_layer.x) % material_detail_len /*not composite length, yes*/));
        vec3 composite_sample = texture(composite_array, composite_uvs).xyz;
        material_detailing_xy.xyz = composite_sample.zxy - 0.5;
        material_detailing_xy.w = -(composite_sample.x - 0.5);
        material_detailing_zw.zw = vec2(-(composite_sample.x - 0.5), composite_sample.y - 0.5);
        material_detailing_xy.y = 0.0;
        fine_slopes = previewSlopes(composite_sample.xy);
    } else {
        material_detailing_zw.zw = material_detailing_zw.xy;
        fine_slopes = previewSlopes(material_detail_sample.xy + 0.5);
    }

    vec4 scaled_lut_4 = vec4(lut_4.xy * max((base_data_roughness - 0.5) * lut_4.z, 0.0) * 4, 0.0, 0.0);
    lut_4 = lut_4 + scaled_lut_4;
    material_detailing_xy.zw = base_data_sample.wz * vec2(1, -0.4) + vec2(-0.5, 0.4);
    // r15.z
    float detail_roughness = clamp(dot(lut_4, material_detailing_xy) + detail_layer.w, 0.0, 1.0);

    vec4 scaled_lut_3 = vec4(lut_3.xy * max((base_data_roughness - 0.5) * lut_3.z, 0.0) * 4, 0.0, 0.0);
    lut_3 = lut_3 + scaled_lut_3;
    vec4 modified_material_detail_tiling = material_detailing_xy;
    float temp_r15w = clamp(material_detailing_xy.y + 0.5, 0.0, 1.0);
    modified_material_detail_tiling.w = ao * (ao * (1 - temp_r15w) + temp_r15w);
    // r15.w
    float detail_intensity = clamp(dot(lut_3, modified_material_detail_tiling) + detail_layer.z, 0.0, 1.0);

    vec4 scaled_metallic_detail_controls = vec4(metallic_detail_controls.xy * max((base_data_roughness - 0.5) * metallic_detail_controls.z, 0.0) * 4, 0.0, 0.0);
    metallic_detail_controls = metallic_detail_controls + scaled_metallic_detail_controls;
    // r15.x
    float detail_metallic = clamp(lut_6.w + dot(metallic_detail_controls, material_detailing_xy), 0.0, 1.0);

    vec3 scaled_specular_detail_controls = vec3(specular_detail_controls.xy * max((base_data_roughness - 0.5) * specular_detail_controls.z, 0.0) * 4, 0.0);
    scaled_specular_detail_controls = scaled_specular_detail_controls + specular_detail_controls.xyz;
    // r15.y
    float detail_specular = clamp(specular_detail_controls.w + dot(scaled_specular_detail_controls, material_detailing_xy.xyz), 0.0, 1.0);

    // fork (FORK.md 270): the fine bumps are added to the base as slopes, both turned the same
    // way (they went in mirrored, dents for bumps), and the woven kind 4 gets its weave.
    vec2 base_slopes = normal.xy / max(normal.z, 0.0078);
    lut_2.w = detail_intensity * (lut_2.w - 1.0) + 1.0;
    lut_2.w = detail_roughness * (lut_5.w - lut_2.w) + lut_2.w;
    vec2 paint_slopes = base_slopes + fine_slopes * detail_layer.y * lut_2.w;
    normal_modified = normalize(vec3(paint_slopes, 1.0));
    coat_slopes += base_slopes;

    // the rainbow: thickness and strength (columns 14 and 15), start and end (column 13)
    vec3 signals = vec3(material_detailing_xy.xy, base_data_roughness - 0.5);
    vec4 lut_13 = vec4(0.0);
    float rainbow = 0.0;
    float rainbow_thickness = 0.0;
    if (textureSize(material_lut, 0).x >= 16) {
        lut_13 = texelFetch(material_lut, ivec2(13, material_lut_row), 0);
        rainbow_thickness = tableSignal(texelFetch(material_lut, ivec2(14, material_lut_row), 0), signals);
        rainbow = tableSignal(texelFetch(material_lut, ivec2(15, material_lut_row), 0), signals);
    }

    vec3 camo_sample = vec3(0);
    vec4 camo_result = vec4(0);
    vec3 camo_combined_1 = vec3(0);
    float camo_mix = 0;

    if (camo_controls.w >= 0.0) {
        vec4 camo_color_1 = texelFetch(material_lut, ivec2(16, material_lut_row), 0);
        vec4 camo_color_2 = texelFetch(material_lut, ivec2(17, material_lut_row), 0);
        vec4 camo_color_3 = texelFetch(material_lut, ivec2(18, material_lut_row), 0);
        vec4 camo_color_4 = texelFetch(material_lut, ivec2(19, material_lut_row), 0);
        float camo_control_extra = texelFetch(material_lut, ivec2(20, material_lut_row), 0).w;

        vec3 camo_uvs = vec3(detail_tile_factor_mult * camo_controls.z * fragUV1, camo_controls.w);
        camo_sample = clamp((texture(customization_camo_tiler_array, camo_uvs).xyz - 0.5) * camo_controls.xxx + camo_controls.yyy, 0.0, 1.0);
        camo_result = mix(camo_color_1, camo_color_2, camo_sample.x);
        camo_result = mix(camo_result, camo_color_3, camo_sample.y);
        camo_result = mix(camo_result, camo_color_4, camo_sample.z);

        if (base_color.w != 1.0) {
            float camo_edge_wear = max((base_data_roughness - 0.5) * camo_color_4.w, 0.0) * 4;
            camo_combined_1 = vec3(camo_edge_wear * camo_color_2.w, camo_edge_wear * camo_color_3.w, 0.0);
            vec3 camo_combined_2 = vec3(camo_color_2.w, camo_color_3.w, camo_color_4.w);
            camo_combined_1 = camo_combined_1 + camo_combined_2;
            camo_mix = clamp(dot(camo_combined_1, material_detailing_xy.xyz) - camo_control_extra, 0.0, 1.0);
            base_color.xyz = mix(camo_result.xyz, base_color.xyz, camo_mix);
            detail_metallic = max(detail_metallic - (1.0 - camo_mix), 0.0);
            rainbow_thickness *= camo_mix;
            float camo_tiling = detail_tiling.w * (1.0 - camo_mix);
            roughness = camo_tiling * (camo_color_1.w - roughness) + roughness;
        } else {
            base_color.xyz = camo_result.xyz;
            camo_mix = 1.0;
        }
    } else {
        camo_mix = 1.0;
    }

    // pattern mask (capes returned above and never get here)
    if (base_color.w != 3.0) {
        vec4 pattern_color = texelFetch(pattern_lut, ivec2(0, 0), 0);
        if (pattern_color.w != -1.0) {
            int depth = textureSize(pattern_masks_array, 0).z;
            vec4 pattern_controls_1 = texelFetch(pattern_lut, ivec2(1, 0), 0);
            float pattern_edge_wear = max((base_data_roughness - 0.5) * pattern_controls_1.z, 0.0) * 4.0;
            vec3 pattern_normal = vec3(pattern_controls_1.xy * pattern_edge_wear, 0.0) + pattern_controls_1.xyz;
            float pattern_mix = clamp(dot(pattern_normal, material_detailing_xy.xyz) + pattern_controls_1.w, 0.0, 1.0);
            vec3 pattern_mask_uv = vec3(fragUV0, float(int(pattern_color.w) % depth));
            float mask_sample = clamp(100 * (texture(pattern_masks_array, pattern_mask_uv).x - 0.5), 0.0, 1.0);
            float pattern_mix_masked = pattern_mix * mask_sample;
            if (pattern_mix_masked > 0.0) {
                base_color.xyz = mix(base_color.xyz, pattern_color.xyz, pattern_mix_masked);
                if (base_color.w != 1.0) {
                    float pattern_roughness = min(detail_roughness - (pattern_mix_masked * pattern_mix_masked) + 1.0, 1.0);
                    detail_metallic = detail_metallic * pattern_roughness;
                    float pattern_control_2 = texelFetch(pattern_lut, ivec2(2, 0), 0).w;
                    pattern_mix = max(pattern_mix * mask_sample - detail_roughness, 0.0) * (1.0 / (2.0 - roughness));
                    roughness = pattern_mix * (pattern_roughness - roughness) + roughness;
                    detail_specular = pattern_mix_masked * (0.5 - detail_specular) + detail_specular;
                    // fork (FORK.md 270): painted over the coat and the rainbow
                    coat *= 1.0 - pattern_mix_masked;
                    rainbow_thickness *= 1.0 - pattern_mix_masked;
                }
                if (base_color.w == 4.0) {
                    normal_modified = normalize(vec3(mix(paint_slopes, coat_slopes, pattern_mix_masked), 1.0));
                }
            }
        }
    }

    bvec2 decal_range = lessThan(abs(fragUV2 - 0.5), vec2(0.5));
    if(use_decals && decal_range.x && decal_range.y) {
        vec4 decal_sheet_size = vec4(textureSize(decal_sheet, 0).xy, 0, 0);
        decal_sheet_size.zw = max(decal_sheet_size.xy, vec2(1.0));

        // note: spelled as "decal_normal_intentity" in files
        float decal_normal_intensity = decal_normal_intentity;
        float decal_id_val = max(floor(decal_id + 0.5), 0.0);

        // r27
        vec4 decal_size_xyzw = vec4(max(decal_size_x, 1.0), max(decal_size_y, 1.0), decal_sheet_size.zw * fragUV2);
        vec2 decal_offset = fragUV2 * decal_sheet_size.zw + (decal_id_val * vec2(decal_id_offset_x, -decal_id_offset_y));
        decal_offset = decal_offset / decal_sheet_size.zw;

        vec2 decal_lut_size = vec2(decal_lut_size_x, decal_lut_size_y);
        if (decal_lut_size_x > 1.0 || decal_lut_size_y > 1.0) {
            decal_lut_size = decal_lut_size  / decal_sheet_size.zw;
        }
        vec2 temp = min(max(vec2(1.0) / decal_sheet_size.zw, decal_lut_size), vec2(1.0));
        decal_lut_size = vec2(1) - temp;
        temp = temp * vec2(1.0/6.0, 1.0/3.0);

        float decal_lut_id_val = clamp(floor(decal_lut_id + 0.5), 0.0, 5.0);

        vec4 decal_sample = texture(decal_sheet, fragUV2);

        bvec2 decal_size_scaled_down = lessThan(decal_size_xyzw.zw, decal_size_xyzw.xy);
        if (decal_size_scaled_down.x && decal_size_scaled_down.y) {
            decal_sample = texture(decal_sheet, decal_offset);
            if (use_decal_rgb_channels > 0.5) {
                float channel = (decal_channel_selection == 2.0) ? decal_sample.z : decal_sample.x;
                channel = (decal_channel_selection == 1.0) ? decal_sample.y : channel;

                float decal_lut_id_plus_half = decal_lut_id_val + 0.5;
                vec4 decal_lut_offset = vec4(decal_lut_id_plus_half, 0.5, decal_lut_id_plus_half, 1.5);
                decal_lut_offset = decal_lut_offset * temp.xyxy + decal_lut_size.xyxy;

                vec2 decal_lut_offset_2 = vec2(decal_lut_id_plus_half, 2.5);
                decal_lut_offset_2 = decal_lut_offset_2 * temp.xy + decal_lut_size.xy;

                vec3 decal_red_sample = texture(decal_sheet, decal_lut_offset.xy).xyz;
                vec3 decal_green_sample = texture(decal_sheet, decal_lut_offset.zw).xyz;
                vec3 decal_blue_sample = texture(decal_sheet, decal_lut_offset_2.xy).xyz;

                float channel_mix_1 = (channel < 1.0/3.0) ? 1.0 : 0.0;
                float channel_mix_2 = (channel < 2.0/3.0 && channel >= 1.0/3.0) ? 1.0 : 0.0;
                float channel_mix_3 = (channel >= 2.0/3.0) ? 1.0 : 0.0;

                decal_sample.xyz = channel_mix_2 * decal_red_sample + (channel_mix_1 * decal_blue_sample + (channel_mix_3 * decal_green_sample));
            }
        }

        bvec2 decal_uv_in_scalarfield = lessThan(vec2(fragUV2.x, 1 - fragUV2.y), decal_scalarfield_end);
        if (decal_uv_in_scalarfield.x && decal_uv_in_scalarfield.y) {
            float inv_normal_offset = max(1 - decal_normal_offset, 0.001);

            vec2 offset = vec2(0.5) / decal_sheet_size.xy;

            float decal_sheet_alpha_neg_x = texture(decal_sheet, vec2(fragUV2.x - offset.x, fragUV2.y)).w;
            decal_sheet_alpha_neg_x = decal_sheet_alpha_neg_x - decal_normal_offset;
            decal_sheet_alpha_neg_x = clamp(decal_sheet_alpha_neg_x / inv_normal_offset, 0.0, 1.0);

            float decal_sheet_alpha_pos_x = texture(decal_sheet, vec2(fragUV2.x + offset.x, fragUV2.y)).w;
            decal_sheet_alpha_pos_x = decal_sheet_alpha_pos_x - decal_normal_offset;
            decal_sheet_alpha_pos_x = clamp(decal_sheet_alpha_pos_x / inv_normal_offset, 0.0, 1.0);

            float decal_sheet_alpha_neg_y = texture(decal_sheet, vec2(fragUV2.x, fragUV2.y - offset.y)).w;
            decal_sheet_alpha_neg_y = decal_sheet_alpha_neg_y - decal_normal_offset;
            decal_sheet_alpha_neg_y = clamp(decal_sheet_alpha_neg_y / inv_normal_offset, 0.0, 1.0);

            float decal_sheet_alpha_pos_y = texture(decal_sheet, vec2(fragUV2.x, fragUV2.y + offset.y)).w;
            decal_sheet_alpha_pos_y = decal_sheet_alpha_pos_y - decal_normal_offset;
            decal_sheet_alpha_pos_y = clamp(decal_sheet_alpha_pos_y / inv_normal_offset, 0.0, 1.0);

            float temp_alpha_x = decal_sheet_alpha_pos_x - decal_sheet_alpha_neg_x;
            float temp_alpha_y = decal_sheet_alpha_pos_y - decal_sheet_alpha_neg_y;
            vec2 temp_intensity = vec2(temp_alpha_x, temp_alpha_y) * decal_normal_intensity;

            float offset_alpha = decal_sample.w - decal_alpha_offset;
            decal_sample.w = clamp((offset_alpha / inv_normal_offset) * decal_alpha_sharpness, 0.0, 1.0);

            float normal_opacity = (underlying_normal_behind_decal_opacity - 1.0) * decal_sample.w + 1.0;
            vec3 temp_normal_modified = normal_modified * normal_opacity;

            float inv_normal_opacity = (1.0 - underlying_normal_behind_decal_opacity) * decal_sample.w;

            vec3 result_normal = -normal_modified * normal_opacity + normal;
            normal_modified = inv_normal_opacity * result_normal + temp_normal_modified;
        }

        float decal_mix = clamp(decal_sample.w - detail_roughness, 0.0, 1.0);
        vec3 temp_color = decal_sample.xyz - base_color.xyz;
        base_color.xyz = temp_color * decal_mix + base_color.xyz;
        detail_metallic = detail_metallic * (1.0 - decal_mix);
        rainbow_thickness *= 1.0 - decal_mix;
        roughness = max(decal_mix - detail_intensity, 0.0) * (0.4 - roughness) + roughness;
    }

    lut_2.xyz = detail_intensity * (lut_2.xyz - base_color.xyz) + base_color.xyz;
    roughness = detail_tiling.z * detail_intensity * (detail_tiling.y - roughness) + roughness;
    float camo_roughness = detail_roughness * camo_mix;
    lut_2.xyz = camo_roughness * (lut_6.xyz - lut_2.xyz) + lut_2.xyz;
    camo_roughness = camo_roughness * detail_roughness;
    lut_2.xyz = camo_roughness * (lut_5.xyz - lut_2.xyz) + lut_2.xyz;
    lut_2.xyz = max(lut_2.xyz, vec3(0.000061));
    bvec3 notVerySmall = lessThan(vec3(0.04045), lut_2.xyz);
    vec3 srgb_temp = lut_2.xyz * vec3(0.947867) + vec3(0.052133);
    srgb_temp = gamma(srgb_temp, 2.4);
    lut_2.xyz = lut_2.xyz * vec3(0.0774);
    vec3 temp;
    temp.x = notVerySmall.x ? srgb_temp.x : lut_2.x;
    temp.y = notVerySmall.y ? srgb_temp.y : lut_2.y;
    temp.z = notVerySmall.z ? srgb_temp.z : lut_2.z;
    lut_2.xyz = temp;

    // r17.z - 0.5
    float dirt_ao = 0.5;
    dirt_ao = clamp(dirt_ao * 2, 0.0, 1.0);
    vec3 dirty_color = lut_2.xyz * dirt_ao * vec3(0.7);
    dirty_color = lut_2.xyz * vec3(0.3) + dirty_color;

    float dirt_roughness = 0.7;
    vec4 weathering_special = vec4(0.5);
    float weathering_dirt_roughness = (clamp(weathering_special.z * 0.5 + (dirt_roughness - clamp(base_data_roughness - 0.5, 0.0, 1.0) * 5.0), 0.0, 1.0) - 0.5) * 5.0;
    float weathering_amount = 1.0;

    uint material = 1 << material_lut_row;
    bool damage_mask_selection = (uint(damage_mask_selector) & material) > 0;
    // r13.z (also probably only for vehicles, so...)
    float damage_weathering_amount = damage_mask_selection ? clamp(weathering_amount, 0.0, 1.0) : 0.0;

    weathering_dirt_roughness = damage_weathering_amount * min(clamp(weathering_dirt_roughness * clamp(2 * (weathering_amount - 0.5), 0.0, 1.0), 0.0, 1.0), 0.75);

    base_color.xyz = weathering_dirt_roughness * (dirty_color - lut_2.xyz) + lut_2.xyz;
    detail_specular = detail_specular - weathering_dirt_roughness * detail_specular;

    roughness = clamp(weathering_dirt_roughness * (0.8 - roughness) + roughness, 0.0, 1.0);

    // fork (FORK.md 167): glowing rows. Column 13 holds the strength in x, on every surface kind
    // but cloth (column 0 w = 1); smoother parts glow more. The factor 1000 is the game's.
    vec3 glow = vec3(0.0);
    if (textureSize(material_lut, 0).x > 13 && abs(texelFetch(material_lut, ivec2(0, material_lut_row), 0).w - 1.0) > 0.5) {
        float strength = max(texelFetch(material_lut, ivec2(13, material_lut_row), 0).x, 0.0);
        glow = max(base_color.xyz, vec3(0.0)) * (1.0 - roughness) * strength * 1000.0;
    }

    normal_modified = normalize(normal_modified);

    // fork (FORK.md 270): what depends on the viewing angle; bakes have none and skip it
    float facing = viewFacing(normal_modified);
    vec3 tint = vec3(1.0);
    if (facing >= 0.0) {
        if (textureSize(material_lut, 0).x >= 14 && abs(base_color.w - 1.0) < 0.5) {
            // cloth: fuzz catches the light at the edges (column 12)
            vec4 fuzz = texelFetch(material_lut, ivec2(12, material_lut_row), 0);
            vec3 main_color = sqrt(max(texelFetch(material_lut, ivec2(0, material_lut_row), 0).rgb, vec3(0.0)));
            vec3 fuzz_color = clamp(mix(fuzz.rgb, main_color, lut_13.x), 0.0, 1.0);
            base_color.xyz = mix(base_color.xyz, fuzz_color, clamp(fuzz.a, 0.0, 1.0) * (1.0 - min(facing, 1.0)));
        }
        float amount = clamp(rainbow * rainbow_thickness, 0.0, 1.0);
        ivec2 rainbow_size = textureSize(ibl_iridescence_generic_lut, 0);
        if (amount > 0.0 && rainbow_size.x > 1) {
            float start = clamp(lut_13.z, 0.0, 1.0);
            float x = start + (1.0 - start) * clamp(lut_13.w, 0.0, 1.0) * rainbow_thickness;
            x = x * x * x * x;
            vec2 half_texel = 0.5 / vec2(rainbow_size);
            vec3 film = textureLod(ibl_iridescence_generic_lut, clamp(vec2(x, facing), half_texel, 1.0 - half_texel), 0.0).rgb;
            vec3 f0 = max(mix(vec3(detail_specular * 0.08), base_color.xyz, detail_metallic), vec3(0.01));
            vec3 fresnel = f0 + (1.0 - f0) * pow(1.0 - min(facing, 1.0), 5.0);
            float darkness = clamp(1.0 - dot(base_color.xyz, vec3(0.3, 0.59, 0.11)), 0.0, 1.0);
            tint = mix(vec3(1.0), film / fresnel * darkness, amount);
        }
    }

    base_color.xyz = sRGBFromIntensity(base_color.xyz);

    fragColor = calculateCoatedLighting(vec4(base_color.xyz, 1.0), roughness, detail_metallic, detail_specular * 0.08, tint, base_data_sample.z, normal_modified, coat, coat_roughness, normalize(vec3(coat_slopes, 1.0)), 1.2, 1.0);
    fragColor = addGlow(fragColor, glow);
}
