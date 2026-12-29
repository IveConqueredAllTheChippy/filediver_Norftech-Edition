// note - this file is meant to be included in other shader source, not to be used standalone
// hence the missing #version directive

layout (location = 0) out vec4 gBaseColor;
layout (location = 1) out vec4 gNormal;
layout (location = 2) out vec4 gOcclusionRoughnessMetallic;
layout (location = 3) out vec4 gGlow; // fork (FORK.md 167)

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

// fork (FORK.md 167): the glow gets a picture of its own; its brightness is left to the user.
vec4 addGlow(vec4 color, vec3 glow) {
    float top = max(glow.r, max(glow.g, glow.b));
    vec3 shown = glow / (1.0 + top);
    gGlow = vec4(pow(shown, vec3(1.0 / 2.2)), 1.0);
    return color;
}
