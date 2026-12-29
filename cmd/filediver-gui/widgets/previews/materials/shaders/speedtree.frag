#version 430 core

#include "utils.frag"
#include "lighting.frag"
#include "grading.frag"

out vec4 fragColor;

in vec3 fragPosition;
in vec2 fragUV0;
in mat3 dbg_fragTBN;
in mat3 dbg_fragITBN;

layout(shared, binding = 0) uniform SpeedtreeBlock {
    float grading_group_id;
    float grading_group_id_secondworld;
    float grading_group_id_thirdworld;
    float grading_group_id_trunk;
    float world_grading_color_value_variation;
    float ss_intensity_mult;
    float world;
    float opacity_threshold;
    vec3 bottom_color_tint;
    vec3 top_color_tint;
    float up_fade_distance;
    float up_fade_curve;
};

uniform sampler2D tex0;
uniform sampler2D tex1;
uniform sampler2D tex2;

float group(vec3 ids) {
    float selectId = world < 0.667 ? ids.y : ids.z;
    selectId = world < 0.333 ? ids.x : selectId;
    return selectId;
}

vec3 graded(vec3 color, float tex2_alpha) {
    float worldval = (abs(fract(world*12) - 0.5) * 2 - 1) * world_grading_color_value_variation + 1;
    float subsurface = 1.0 - min(clamp(clamp(floor(tex2_alpha * 63.75) / 63.0, 0.0, 1.0) * ss_intensity_mult, 0.0, 1.0) * 100, 1.0);
    int leafGroup = gradingPixel(group(vec3(grading_group_id, grading_group_id_secondworld, grading_group_id_thirdworld)));
    int trunkGroup = gradingPixel(grading_group_id_trunk);

    mat4 leafGrading = mat4(1.0);
    if (leafGroup >= 0) {
        leafGrading = gradingMatrix(leafGroup);
    }
    mat4 trunkGrading = mat4(1.0);
    if (trunkGroup >= 0) {
        trunkGrading = gradingMatrix(trunkGroup);
    }
    vec3 leafGraded = gradeColor(color, leafGrading);
    vec3 trunkGraded = gradeColor(color, trunkGrading);

    return (-leafGraded * worldval + trunkGraded) * subsurface + (leafGraded * worldval);
}

void main() {
    vec4 albedoOpacity = texture(tex0, fragUV0);
    if(albedoOpacity.w < opacity_threshold) {
        discard;
    }

    // fork (FORK.md 168): r specular level, g roughness, b occlusion, a light through the leaf
    vec4 tex2_sample = texture(tex2, fragUV0);
    vec3 albedo = clamp(graded(albedoOpacity.xyz, tex2_sample.a), 0.0, 1.0); // display values, see FORK.md 168
    if (top_color_tint != vec3(0.0)) { // zero = the material does not have the setting
        float up = pow(clamp(fragPosition.y / max(up_fade_distance, 0.001), 0.0, 1.0), max(up_fade_curve, 0.001));
        albedo *= mix(bottom_color_tint, top_color_tint, up);
    }

    // fork: leaf normals are packed turned by 45 degrees (octahedral), not as plain x and y
    vec2 packedNormal = texture(tex1, fragUV0).xy * 2.0 - 1.0;
    vec3 normal = vec3(packedNormal.x + packedNormal.y, packedNormal.x - packedNormal.y, 0.0) * 0.5;
    normal.z = 1.0 - abs(normal.x) - abs(normal.y);
    normal = normalize(normal);

    normal.x = -normal.x;
    vec3 view = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
    if (view.z < 0.0) { // the leaf's back: the bent normal is mirrored at the leaf, as in the game
        normal.z = -normal.z;
    }

    float ao = mix(1.0, clamp(tex2_sample.b, 0.0, 1.0), abs(dot(normal, view)));
    float gloss = 1.0 - clamp(tex2_sample.g, 0.0, 1.0);
    // light on the other side shines through leaves; wood has none
    float through = clamp(clamp(floor(tex2_sample.a * 63.75) / 63.0, 0.0, 1.0) * ss_intensity_mult, 0.0, 1.0);

    vec3 lightDirection = normalize(fragTangentLightPosition - fragTangentFragmentPosition);
    vec3 lightColor = vec3(0.7);
    float facing = dot(normal, lightDirection);
    vec3 diffuse = mix(max(facing, 0.0), abs(facing), through) * lightColor;
    vec3 halfwayDirection = normalize(lightDirection + view);
    vec3 specular = pow(max(dot(normal, halfwayDirection), 0.0), 32.0) * gloss * lightColor;

    fragColor = vec4(albedo * ((mix(vec3(1.0), diffuse, 0.6) + 0.5 * specular) * mix(0.5, 1.0, ao)), 1.0);
}
