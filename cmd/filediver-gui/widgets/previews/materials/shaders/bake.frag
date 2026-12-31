// note - this file is meant to be included in other shader source, not to be used standalone
// hence the missing #version directive

layout (location = 0) out vec4 gBaseColor;
layout (location = 1) out vec4 gNormal;
layout (location = 2) out vec4 gOcclusionRoughnessMetallic;
layout (location = 3) out vec4 gGlow; // fork (FORK.md 167)

// fork (FORK.md 169): the game's specular level (0.5 = ordinary 4 percent) with wetness on every second pixel, averaged.
float wetSpecular(float specular, float wetness) {
    return 0.08 * mix(clamp(specular, 0.0, 1.0), clamp(wetness, 0.0, 1.0), 0.5);
}

vec4 calculateLighting(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, float saturation, float contrast) {
    gBaseColor = base_color;
    gNormal = vec4(normal * 0.5 + 0.5, 1.0);
    gOcclusionRoughnessMetallic.x = ambient_occlusion;
    gOcclusionRoughnessMetallic.y = roughness;
    gOcclusionRoughnessMetallic.z = metallic;
    gOcclusionRoughnessMetallic.w = 1.0;
    gGlow = vec4(0.0, 0.0, 0.0, 1.0);

    return base_color;
}

// fork (FORK.md 270): a texture has no viewer: -1 leaves out what depends on the angle.
float viewFacing(vec3 normal) {
    return -1.0;
}

// fork (FORK.md 270): the pictures have no place for a clear coat, so they hold the paint below it.
vec4 calculateCoatedLighting(vec4 base_color, float roughness, float metallic, float specular, vec3 specular_tint, float ambient_occlusion, vec3 normal, float coat, float coat_roughness, vec3 coat_normal, float saturation, float contrast) {
    return calculateLighting(base_color, roughness, metallic, specular, ambient_occlusion, normal, saturation, contrast);
}

// fork (FORK.md 271): skin bakes its plain values.
vec4 calculateSkinLighting(vec4 base_color, float roughness, float specular, vec3 scatter, float ambient_occlusion, vec3 normal, vec3 soft_normal) {
    return calculateLighting(base_color, roughness, 0.0, specular, ambient_occlusion, normal, 1.0, 1.0);
}

// fork (FORK.md 167): the glow gets a picture of its own; its brightness is left to the user.
vec4 addGlow(vec4 color, vec3 glow) {
    float top = max(glow.r, max(glow.g, glow.b));
    vec3 shown = glow / (1.0 + top);
    gGlow = vec4(pow(shown, vec3(1.0 / 2.2)), 1.0);
    return color;
}

// Upstream's form: the light the surface gives off comes along.
vec4 calculateLighting(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, vec3 emissive_color, float emissive_intensity, float saturation, float contrast) {
    vec4 color = calculateLighting(base_color, roughness, metallic, specular, ambient_occlusion, normal, saturation, contrast);
    return addGlow(color, emissive_color * emissive_intensity);
}
