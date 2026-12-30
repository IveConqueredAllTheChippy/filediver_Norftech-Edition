// note - this file is meant to be included in other shader source, not to be used standalone
// hence the missing #version directive

in vec3 fragTangentLightPosition; // tangent meaning in tangent space
in vec3 fragTangentViewPosition;
in vec3 fragTangentFragmentPosition;
// fork: studio light rig directions, tangent space (see object.vert)
in vec3 fragTangentKeyDir;
in vec3 fragTangentFillDir;
in vec3 fragTangentRimDir;
in vec3 fragTangentUpDir;

uniform sampler2D ibl_brdf_lut;

layout(shared, binding = 10) uniform LightingBlock {
    vec3 ambient_color;
    vec3 light_color;
    // fork: studio lighting (viewport presets). When off, the classic camera light above is used.
    bool studio_lighting;
    vec3 key_color;
    vec3 fill_color;
    vec3 rim_color;
    vec3 sky_color;
    vec3 ground_color;
};

// Upstream lighting: one light at the camera.
vec4 calculateLightingClassic(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, float saturation, float contrast) {
    vec3 ambient = ambient_color * ambient_occlusion;
    vec3 lightDirection = normalize(fragTangentLightPosition - fragTangentFragmentPosition);
    vec3 diffuse = max(dot(normal, lightDirection), 0) * light_color;

    vec3 specularColor = mix(vec3(max(specular, 0.04)), base_color.rgb, metallic);

    vec3 viewDirection = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 reflectDirection = reflect(-lightDirection, normal);
    vec3 halfwayDirection = normalize(lightDirection + viewDirection);

    // blinn specular reflectance
    float NdH = max(dot(normal, halfwayDirection), 0.001);
    float HdV = max(dot(halfwayDirection, viewDirection), 0.001);
    float NdL = max(dot(normal, lightDirection), 0.0);
    float NdV = max(dot(normal, viewDirection), 0.001);

    vec3 specularFresnel = mix(specularColor, ambient, pow(1.01 - HdV, 5.0));
    float k = 1.999 / (roughness * roughness);

    vec3 blinnSpecularRef = min(1.0, 3.0 * 0.0398 * k) * pow(NdH, min(10000.0, k)) * specularFresnel * vec3(NdL);
    vec3 diffRef = (vec3(1.0) - specularFresnel) * (1.0 / 3.1415926) * NdL;

    vec3 reflectedLight = blinnSpecularRef * light_color;
    vec3 diffuseLight = diffRef * light_color;

    // ibl lighting
    vec2 brdf = texture(ibl_brdf_lut, vec2(max(NdV, 0.0), roughness)).xy;
    vec3 iblspec = min(vec3(0.99), mix(specularColor, vec3(1.0), pow(1.01 - NdV, 5.0))) * brdf.x + brdf.y;
    reflectedLight += iblspec * ambient;
    diffuseLight += ambient * (1.0 / 3.1415926);

    //vec3 specular = pow(NdH, 32.0) * light_color;
    // adjust saturation
    base_color.rgb = rgb2hsv(base_color.rgb);
    base_color.g *= saturation;
    base_color.rgb = hsv2rgb(base_color.rgb);
    // adjust contrast
    base_color.rgb = (base_color.rgb - 0.5) * contrast + 0.5;

    return vec4(diffuseLight * mix(base_color.rgb, vec3(0.0), metallic) + reflectedLight, 1.0);
}

// fork: sky/ground ambient for a tangent-space direction.
vec3 hemisphereAmbient(vec3 dir) {
    float up = dot(dir, normalize(fragTangentUpDir)) * 0.5 + 0.5;
    return mix(ground_color, sky_color, clamp(up, 0.0, 1.0));
}

// fork: one directional light, same Blinn model as the classic path.
void addDirectionalLight(vec3 lightDirection, vec3 color, vec3 normal, vec3 viewDirection, vec3 specularColor, vec3 fresnelAmbient, float k, inout vec3 diffuseLight, inout vec3 reflectedLight) {
    vec3 halfwayDirection = normalize(lightDirection + viewDirection);
    float NdH = max(dot(normal, halfwayDirection), 0.001);
    float HdV = max(dot(halfwayDirection, viewDirection), 0.001);
    float NdL = max(dot(normal, lightDirection), 0.0);
    vec3 specularFresnel = mix(specularColor, fresnelAmbient, pow(1.01 - HdV, 5.0));
    reflectedLight += min(1.0, 3.0 * 0.0398 * k) * pow(NdH, min(10000.0, k)) * specularFresnel * NdL * color;
    diffuseLight += (vec3(1.0) - specularFresnel) * (1.0 / 3.1415926) * NdL * color;
}

// fork (FORK.md 169): the game's specular level (0.5 = ordinary 4 percent) with wetness on every second pixel, averaged.
float wetSpecular(float specular, float wetness) {
    return 0.08 * mix(clamp(specular, 0.0, 1.0), clamp(wetness, 0.0, 1.0), 0.5);
}

// Normal is expected to be in tangent space
vec4 calculateLighting(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, float saturation, float contrast) {
    if (!studio_lighting) {
        return calculateLightingClassic(base_color, roughness, metallic, specular, ambient_occlusion, normal, saturation, contrast);
    }
    vec3 viewDirection = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 specularColor = mix(vec3(max(specular, 0.04)), base_color.rgb, metallic);
    float NdV = max(dot(normal, viewDirection), 0.001);
    float k = 1.999 / (roughness * roughness);

    vec3 ambient = hemisphereAmbient(normal) * ambient_occlusion;
    vec3 diffuseLight = vec3(0.0);
    vec3 reflectedLight = vec3(0.0);
    addDirectionalLight(normalize(fragTangentKeyDir), key_color, normal, viewDirection, specularColor, ambient, k, diffuseLight, reflectedLight);
    addDirectionalLight(normalize(fragTangentFillDir), fill_color, normal, viewDirection, specularColor, ambient, k, diffuseLight, reflectedLight);
    // rim: strongest on edges seen side-on
    float rimEdge = 0.35 + 0.65 * pow(1.0 - NdV, 2.0);
    addDirectionalLight(normalize(fragTangentRimDir), rim_color * rimEdge, normal, viewDirection, specularColor, ambient, k, diffuseLight, reflectedLight);

    // ibl lighting, with the reflection picking up sky or ground
    vec3 reflectAmbient = hemisphereAmbient(reflect(-viewDirection, normal)) * ambient_occlusion;
    vec2 brdf = texture(ibl_brdf_lut, vec2(NdV, roughness)).xy;
    vec3 iblspec = min(vec3(0.99), mix(specularColor, vec3(1.0), pow(1.01 - NdV, 5.0))) * brdf.x + brdf.y;
    reflectedLight += iblspec * reflectAmbient;
    diffuseLight += ambient * (1.0 / 3.1415926);

    base_color.rgb = rgb2hsv(base_color.rgb);
    base_color.g *= saturation;
    base_color.rgb = hsv2rgb(base_color.rgb);
    base_color.rgb = (base_color.rgb - 0.5) * contrast + 0.5;

    return vec4(diffuseLight * mix(base_color.rgb, vec3(0.0), metallic) + reflectedLight, 1.0);
}

// fork (FORK.md 167): light the surface gives off. The game's values go far over 1; squeezing the
// brightest channel keeps the hue and still leaves enough over 1 for the bloom.
vec4 addGlow(vec4 color, vec3 glow) {
    float top = max(glow.r, max(glow.g, glow.b));
    return vec4(color.rgb + glow * 1.5 / (1.0 + top), color.a);
}
