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

float reconstructNormalZ(vec2 xy) {
    return sqrt(1.0 - xy.x*xy.x - xy.y*xy.y);
}

float recoverInverseZ(vec2 normal_xy) {
    return inversesqrt(1 - (normal_xy.x * normal_xy.x) - (normal_xy.y * normal_xy.y));
}

vec3 sRGBFromIntensity(vec3 color) {
    vec3 temp = max(color, vec3(0.000061));
    color = temp * 12.92;
    temp = exp2(log2(max(temp, vec3(0.003131))) * 0.416667) * 1.055 - 0.055;
    return min(color, temp);
}

vec3 sRGBToIntensity(vec3 color) {
    color = max(color, vec3(0.000061));
    bvec3 compared = lessThan(vec3(0.04045), color);
    vec3 temp = exp2(log2((color + 0.055) / 1.055) * 2.4);
    color = color / 12.92;
    color.x = compared.x ? temp.x : color.x;
    color.y = compared.y ? temp.y : color.y;
    color.z = compared.z ? temp.z : color.z;
    return color;
}

vec3 rgb2hsv(vec3 c)
{
    vec4 K = vec4(0.0, -1.0 / 3.0, 2.0 / 3.0, -1.0);
    vec4 p = mix(vec4(c.bg, K.wz), vec4(c.gb, K.xy), step(c.b, c.g));
    vec4 q = mix(vec4(p.xyw, c.r), vec4(c.r, p.yzx), step(p.x, c.r));

    float d = q.x - min(q.w, q.y);
    float e = 1.0e-10;
    return vec3(abs(q.z + (q.w - q.y) / (6.0 * d + e)), d / (q.x + e), q.x);
}

vec3 hsv2rgb(vec3 c)
{
    vec4 K = vec4(1.0, 2.0 / 3.0, 1.0 / 3.0, 3.0);
    vec3 p = abs(fract(c.xxx + K.xyz) * 6.0 - K.www);
    return c.z * mix(K.xxx, clamp(p - K.xxx, 0.0, 1.0), c.y);
}

// base and detail should be unpacked already, and this will return an unpacked normal
vec3 reorientNormalMaps(vec3 base, vec3 detail) {
    vec3 t = base + vec3(0, 0, 1);
    vec3 u = detail * vec3(-1, -1, 1);
    return normalize(t*dot(t, u)/t.z - u);
}

vec3 gamma(vec3 color, float value) {
    return exp2(log2(color) * vec3(value));
}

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
