#version 430 core

out vec4 fragColor;

in vec3 fragPosition;
in vec2 fragUV0;
in vec3 fragTangentLightPosition; // tangent meaning in tangent space
in vec3 fragTangentViewPosition;
in vec3 fragTangentFragmentPosition;
in mat3 dbg_fragTBN;
in mat3 dbg_fragITBN;

uniform sampler2D texAlbedo;
uniform sampler2D texNormal;
uniform bool shouldReconstructNormalZ;
uniform sampler2D texLut;
uniform bool useGrayscaleLut; // texAlbedo is a grayscale map indexing texLut's first row
uniform bool ignoreAlbedoAlpha; // alpha holds metalness/roughness, not opacity

// Reconstructs the Z value if Z was truncated from XYZ.
float reconstructNormalZ(vec2 xy) {
    return sqrt(1.0 - xy.x*xy.x - xy.y*xy.y);
}

void main() {
    vec3 normal = texture(texNormal, fragUV0).xyz;

    //fragColor = vec4(normal, 1.0); return;

    normal = normalize(normal * 2.0 - 1.0); // in tangent space
    if (shouldReconstructNormalZ) {
        normal.z = reconstructNormalZ(normal.xy);
    }
    normal.x = -normal.x;

    vec4 albedo = texture(texAlbedo, fragUV0);
    if (useGrayscaleLut) {
        // clamp: the LUT is light at 0 and near black at 1, and wrapping at the edge
        // turned the darkest skin values white; lod 0: neighbouring texels differ a lot
        float x = clamp(albedo.r, 0.5 / 256.0, 1.0 - 0.5 / 256.0);
        albedo = vec4(textureLod(texLut, vec2(x, 0.125), 0.0).rgb, 1.0);
    }
    vec3 ambient = vec3(1.0);
    if (!ignoreAlbedoAlpha && albedo.w < 0.5) {
        discard;
    }

    vec3 lightDirection = normalize(fragTangentLightPosition - fragTangentFragmentPosition);
    vec3 lightColor = vec3(0.7);
    vec3 diffuse = max(dot(normal, lightDirection), 0.0) * lightColor;

    vec3 viewDirection = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    vec3 reflectDirection = reflect(-lightDirection, normal);
    vec3 halfwayDirection = normalize(lightDirection + viewDirection);
    vec3 specular = pow(max(dot(normal, halfwayDirection), 0.0), 32.0) * lightColor;

    fragColor = vec4(albedo.xyz * (mix(ambient, diffuse, 0.6) + 0.5 * specular), 1.0);

    // Normal debugging (ignoring normal map)
    //fragColor = vec4(normalize(dbg_fragTBN * vec3(0.0, 0.0, 1.0)), 1.0);
    // Normal debugging (world space)
    //fragColor = vec4(normalize(dbg_fragTBN * normal), 1.0);
    //fragColor = vec4(normalize(dbg_fragTBN * normal) * 0.5 + 0.5, 1.0);
    // Normal debugging (tangent space)
    //fragColor = vec4(normal, 1.0);
    //fragColor = vec4(normal * 0.5 + 0.5, 1.0);
}