#version 430 core

#include "studio_lights.glsl"

layout(location = 0) in vec3 inPosition;
layout(location = 1) in vec3 inNormal;
layout(location = 2) in vec4 inTangent;
layout(location = 3) in vec3 inBitangent;
layout(location = 4) in vec2 inUV;
layout(location = 5) in vec2 inUV1;
layout(location = 6) in vec2 inUV2;
layout(location = 7) in mat4 instModel;
layout(location = 11) in mat3 normalMat;
layout(location = 14) in uvec4 indices;
layout(location = 15) in vec4 weights;

#define MAX_BONES 256
layout(shared, binding = 11) uniform BoneMatricesBlock {
    uint animate;
    int debugBone;
    mat4 bones[MAX_BONES];
};

out VertexOutput
{
    vec3 fragPosition;
    vec3 fragInstPosition;
    vec3 objPosition;
    vec2 fragUV0;
    vec2 fragUV1;
    vec2 fragUV2;
    vec3 fragTangentLightPosition; // tangent meaning in tangent space
    vec3 fragTangentViewPosition;
    vec3 fragTangentFragmentPosition;
    vec3 fragTangentKeyDir;
    vec3 fragTangentFillDir;
    vec3 fragTangentRimDir;
    vec3 fragTangentUpDir;
    mat3 dbg_fragTBN;
    mat3 dbg_fragITBN;
    mat4 instanceModel;
    vec4 boneOutX;
    vec4 boneOutY;
    vec4 boneOutZ;
    vec4 boneOutW;
};

uniform mat4 projection;
uniform mat4 view;
uniform mat4 model;
uniform vec3 viewPosition;

// fork (FORK.md 250): plants of the first game sway. Their materials (hd1_material.go) have
// these settings; for all others they are 0. Vertex colours are in the UV sets 1 and 2.
uniform float time;
uniform float speed;
uniform vec2 branch_settings; // how far, how often
uniform vec2 detail_settings;

vec3 sway(vec3 worldNormal) {
    vec3 color = vec3(inUV1, inUV2.x); // red: edges of leaves, green: phase, blue: stiffness
    float phase = color.g * 2.0 - 1.0;
    vec2 t = vec2(dot(inPosition, vec3(phase)), phase) + time;
    vec4 w = fract(vec4(t.x * detail_settings.y, t.y * branch_settings.y, t.x * detail_settings.y, t.y * branch_settings.y)
        * speed * vec4(1.975, 0.793, 0.375, 0.193));
    w = abs(fract(w * 2.0 - 0.5) * 2.0 - 1.0);
    w = w * w * (3.0 - 2.0 * w);
    return vec3(worldNormal.xy * (w.x + w.y) * color.r * color.b * detail_settings.x,
        (w.z + w.w) * color.b * branch_settings.x);
}

const mat4 stingrayToGL = mat4(
    1, 0, 0, 0,
    0, 0, 1, 0,
    0, -1, 0, 0,
    0, 0, 0, 1
);

void main() {
    instanceModel = stingrayToGL * instModel;
    vec4 position;
    bool skinned = animate != 0;
    mat3 normalMatrix;
    if (skinned) {
        position = bones[indices.x] * vec4(inPosition, 1.0) * weights.x
            + bones[indices.y] * vec4(inPosition, 1.0) * weights.y
            + bones[indices.z] * vec4(inPosition, 1.0) * weights.z
            + bones[indices.w] * vec4(inPosition, 1.0) * weights.w;
    }
    if (skinned && abs(position.w - 1.0) > 0.01) {
        // fork: bones without a matrix (all zero, or no weights) skin the vertex to the origin,
        // which made static parts of skeleton units vanish (playground monkey bars)
        skinned = false;
    }
    if (!skinned) {
        position = vec4(inPosition, 1.0);
    }
    boneOutX = bones[indices.x][0];
    boneOutY = bones[indices.y][0];
    boneOutZ = bones[indices.z][0];
    boneOutW = bones[indices.w][0];
    gl_Position = projection * view * model * instModel * position;
    if (speed != 0.0) {
        vec4 swayed = instModel * position;
        swayed.xyz += sway(normalize(mat3(instModel) * inNormal));
        gl_Position = projection * view * model * swayed;
    }
    fragPosition = vec3(model * vec4(inPosition, 1.0));
    fragInstPosition = vec3(instanceModel * vec4(inPosition, 1.0));
    objPosition = inPosition;
    fragUV0 = inUV;
    fragUV1 = inUV1;
    fragUV2 = inUV2;

    {
        vec3 boneTangent = inTangent.xyz;
        vec3 boneNormal = inNormal;
        vec3 boneBitangent = inBitangent;
        if (skinned) {
            boneTangent = normalize((bones[indices.x] * vec4(boneTangent, 0.0) * weights.x
                + bones[indices.y] * vec4(boneTangent, 0.0) * weights.y
                + bones[indices.z] * vec4(boneTangent, 0.0) * weights.z
                + bones[indices.w] * vec4(boneTangent, 0.0) * weights.w).xyz);
            boneNormal = normalize((bones[indices.x] * vec4(boneNormal, 0.0) * weights.x
                + bones[indices.y] * vec4(boneNormal, 0.0) * weights.y
                + bones[indices.z] * vec4(boneNormal, 0.0) * weights.z
                + bones[indices.w] * vec4(boneNormal, 0.0) * weights.w).xyz);
            boneBitangent = normalize((bones[indices.x] * vec4(boneBitangent, 0.0) * weights.x
                + bones[indices.y] * vec4(boneBitangent, 0.0) * weights.y
                + bones[indices.z] * vec4(boneBitangent, 0.0) * weights.z
                + bones[indices.w] * vec4(boneBitangent, 0.0) * weights.w).xyz);
        }
        vec3 t = normalize(normalMat * boneTangent);
        vec3 n = normalize(normalMat * boneNormal);
        vec3 b = normalize(normalMat * boneBitangent);
        //t = normalize(t - dot(t, n) * n);
        //vec3 b = cross(n, t);

        mat3 tbn = mat3(t, b, n);
        mat3 itbn = inverse(tbn);

        dbg_fragTBN = tbn;
        dbg_fragITBN = itbn;

        vec3 lightPosition = normalize(viewPosition) * 10000.0; // light behind camera

        fragTangentLightPosition    = itbn * lightPosition;
        fragTangentViewPosition     = itbn * viewPosition;
        fragTangentFragmentPosition = itbn * fragPosition;

        // fork: studio light rig (studio_lights.glsl); plus world up for the sky/ground ambient.
        fragTangentKeyDir  = itbn * key_dir;
        fragTangentFillDir = itbn * fill_dir;
        fragTangentRimDir  = itbn * rim_dir;
        fragTangentUpDir   = itbn * vec3(0.0, 1.0, 0.0);
    }
}
