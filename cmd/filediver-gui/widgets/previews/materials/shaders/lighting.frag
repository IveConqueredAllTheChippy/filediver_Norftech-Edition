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
vec4 calculateLightingClassic(vec4 base_color, float roughness, float metallic, vec3 specularColor, float edge, float ambient_occlusion, vec3 normal, float saturation, float contrast) {
    vec3 ambient = ambient_color * ambient_occlusion;
    vec3 lightDirection = normalize(fragTangentLightPosition - fragTangentFragmentPosition);
    vec3 diffuse = max(dot(normal, lightDirection), 0) * light_color;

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
    vec3 iblspec = min(vec3(0.99), mix(specularColor, max(vec3(edge), specularColor), pow(1.01 - NdV, 5.0))) * brdf.x + brdf.y;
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
// fork: specularColor is the reflection straight on, metals included; edge the reflection at the very edge
vec4 calculateLightingSpecular(vec4 base_color, float roughness, float metallic, vec3 specularColor, float edge, float ambient_occlusion, vec3 normal, float saturation, float contrast) {
    if (!studio_lighting) {
        return calculateLightingClassic(base_color, roughness, metallic, specularColor, edge, ambient_occlusion, normal, saturation, contrast);
    }
    vec3 viewDirection = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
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
    vec3 iblspec = min(vec3(0.99), mix(specularColor, max(vec3(edge), specularColor), pow(1.01 - NdV, 5.0))) * brdf.x + brdf.y;
    reflectedLight += iblspec * reflectAmbient;
    diffuseLight += ambient * (1.0 / 3.1415926);

    base_color.rgb = rgb2hsv(base_color.rgb);
    base_color.g *= saturation;
    base_color.rgb = hsv2rgb(base_color.rgb);
    base_color.rgb = (base_color.rgb - 0.5) * contrast + 0.5;

    return vec4(diffuseLight * mix(base_color.rgb, vec3(0.0), metallic) + reflectedLight, 1.0);
}

vec4 calculateLighting(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, float saturation, float contrast) {
    vec3 specularColor = mix(vec3(max(specular, 0.04)), base_color.rgb, metallic);
    return calculateLightingSpecular(base_color, roughness, metallic, specularColor, 1.0, ambient_occlusion, normal, saturation, contrast);
}

// fork (FORK.md 270): how far a surface faces the viewer, 0 at its edge to 1.
float viewFacing(vec3 normal) {
    return clamp(dot(normal, normalize(fragTangentViewPosition - fragTangentFragmentPosition)), 0.0001, 1.0);
}

float coatFresnel(float cosine) {
    return 0.04 + 0.96 * pow(1.0 - clamp(cosine, 0.0, 1.0), 5.0);
}

// fork (FORK.md 270): one light seen in a clear coat, linear. A point light would shrink to a dot
// on a surface this smooth, so each light is a round panel about 30 degrees wide that gives the
// same amount of light, with an edge as soft as the coat is rough.
vec3 coatHighlight(vec3 lightDirection, vec3 color, vec3 normal, vec3 reflectDirection, float roughness) {
    const float size = 0.26;
    float spread = 0.05 + roughness * 0.9;
    float angle = acos(clamp(dot(reflectDirection, lightDirection), -1.0, 1.0));
    float shape = 1.0 - smoothstep(size - min(spread, size), size + spread, angle);
    float radiance = 1.0 / (3.1415926 * (size * size + spread * spread));
    return shape * radiance * step(0.0, dot(normal, lightDirection)) * color;
}

// fork (FORK.md 270): calculateLighting for the armour table. specular is the reflection straight
// on (0.04 = ordinary), specular_tint colours it (the rainbow), and a clear coat of the given
// amount lies on top with a roughness and normal of its own.
vec4 calculateCoatedLighting(vec4 base_color, float roughness, float metallic, float specular, vec3 specular_tint, float ambient_occlusion, vec3 normal, float coat, float coat_roughness, vec3 coat_normal, float saturation, float contrast) {
    // the metal colour is a display value here, so its tint is one too
    vec3 metalColor = base_color.rgb * pow(max(specular_tint, vec3(0.0)), vec3(1.0 / 2.2));
    vec3 specularColor = clamp(mix(specular * specular_tint, metalColor, metallic), 0.0, 1.0);
    vec4 lit = calculateLightingSpecular(base_color, roughness, metallic, specularColor, 1.0, ambient_occlusion, normal, saturation, contrast);
    if (coat <= 0.0) {
        return lit;
    }
    vec3 viewDirection = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 reflectDirection = reflect(-viewDirection, coat_normal);
    float cover = coat * coatFresnel(dot(coat_normal, viewDirection));
    vec3 seen; // what the coat mirrors: the lights, and the sky and ground around
    if (studio_lighting) {
        seen = coatHighlight(normalize(fragTangentKeyDir), key_color, coat_normal, reflectDirection, coat_roughness)
            + coatHighlight(normalize(fragTangentFillDir), fill_color, coat_normal, reflectDirection, coat_roughness)
            + coatHighlight(normalize(fragTangentRimDir), rim_color, coat_normal, reflectDirection, coat_roughness)
            + sRGBToIntensity(hemisphereAmbient(reflectDirection));
    } else {
        seen = coatHighlight(normalize(fragTangentLightPosition - fragTangentFragmentPosition), light_color, coat_normal, reflectDirection, coat_roughness)
            + sRGBToIntensity(ambient_color);
    }
    // added as light, not as display values, or the 4 percent would hardly show on dark glass
    vec3 mixed = sRGBToIntensity(max(lit.rgb, vec3(0.0))) * (1.0 - cover) + cover * ambient_occlusion * seen;
    return vec4(sRGBFromIntensity(mixed), lit.a);
}

// fork (FORK.md 271): how much more a light reaches below skin than on it, per colour. Light
// that went in comes out a little further on, so it creeps past the shadow edge, red the furthest,
// and the parts that come from deeper see less of the fine bumps.
vec3 lightUnderSkin(vec3 lightDirection, vec3 color, vec3 normal, vec3 soft_normal, vec3 scatter) {
    vec3 facing = mix(vec3(dot(normal, lightDirection)), vec3(dot(soft_normal, lightDirection)), scatter);
    vec3 wrap = scatter * 0.45;
    vec3 soft = max((facing + wrap) / (1.0 + wrap), vec3(0.0));
    return (soft - max(dot(normal, lightDirection), 0.0)) * color * (0.96 / 3.1415926);
}

// fork (FORK.md 271): calculateLighting for skin. scatter is how far light spreads below the
// surface, 0 to 1 per colour; soft_normal is the normal without its fine bumps.
vec4 calculateSkinLighting(vec4 base_color, float roughness, float specular, vec3 scatter, float ambient_occlusion, vec3 normal, vec3 soft_normal) {
    // rough skin does not turn into a mirror at its edges
    vec4 lit = calculateLightingSpecular(base_color, roughness, 0.0, vec3(specular), 1.0 - roughness, ambient_occlusion, normal, 1.0, 1.0);
    vec3 below;
    if (studio_lighting) {
        below = lightUnderSkin(normalize(fragTangentKeyDir), key_color, normal, soft_normal, scatter)
            + lightUnderSkin(normalize(fragTangentFillDir), fill_color, normal, soft_normal, scatter)
            + lightUnderSkin(normalize(fragTangentRimDir), rim_color * 0.35, normal, soft_normal, scatter);
    } else {
        below = lightUnderSkin(normalize(fragTangentLightPosition - fragTangentFragmentPosition), light_color, normal, soft_normal, scatter);
    }
    return vec4(max(lit.rgb + base_color.rgb * below * ambient_occlusion, vec3(0.0)), lit.a);
}

// fork (FORK.md 167): light the surface gives off. The game's values go far over 1; squeezing the
// brightest channel keeps the hue and still leaves enough over 1 for the bloom.
vec4 addGlow(vec4 color, vec3 glow) {
    float top = max(glow.r, max(glow.g, glow.b));
    return vec4(color.rgb + glow * 1.5 / (1.0 + top), color.a);
}

// Upstream's form: the light the surface gives off comes along and is added as it is.
vec4 calculateLighting(vec4 base_color, float roughness, float metallic, float specular, float ambient_occlusion, vec3 normal, vec3 emissive_color, float emissive_intensity, float saturation, float contrast) {
    vec4 lit = calculateLighting(base_color, roughness, metallic, specular, ambient_occlusion, normal, saturation, contrast);
    return vec4(lit.rgb + emissive_color * emissive_intensity, lit.a);
}
