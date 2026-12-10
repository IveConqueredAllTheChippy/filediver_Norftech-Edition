#version 430 core

layout(location = 0) in vec4 inPositionU;
layout(location = 1) in vec4 LODPositionV;
layout(location = 2) in uvec4 packedNormalTangentAOTwosided;
layout(location = 3) in vec4 windParams;
layout(location = 7) in mat4 instModel;
layout(location = 11) in mat3 normalMat;

out vec3 fragPosition;
out vec2 fragUV0;
out vec3 fragTangentLightPosition; // tangent meaning in tangent space
out vec3 fragTangentViewPosition;
out vec3 fragTangentFragmentPosition;
out vec3 fragTangentKeyDir;
out vec3 fragTangentFillDir;
out vec3 fragTangentRimDir;
out vec3 fragTangentUpDir;
out mat3 dbg_fragTBN;
out mat3 dbg_fragITBN;

uniform mat4 view;
uniform mat4 projection;
uniform mat4 model;
// uniform mat3 normalMat; // normal matrix = transpose(inverse(model))
uniform vec3 viewPosition;

uniform sampler2D fibonacci_normal_lut;

void main() {
    mat4 mvp = projection * view * model * instModel;
    gl_Position = mvp * vec4(inPositionU.xyz, 1.0);
    fragPosition = vec3(model * vec4(inPositionU.xyz, 1.0));
    fragUV0 = vec2(inPositionU.w, LODPositionV.w);

    uvec2 topBitsNT = packedNormalTangentAOTwosided.xy >> uvec2(4, 4);
    uvec2 lowBitsNT = packedNormalTangentAOTwosided.xy & uvec2(0xf, 0xf);
    vec3 normal = texelFetch(fibonacci_normal_lut, ivec2(lowBitsNT.x, topBitsNT.x), 0).xyz;
    vec3 tangent = texelFetch(fibonacci_normal_lut, ivec2(lowBitsNT.y, topBitsNT.y), 0).xyz;
    vec3 bitangent = cross(normal, tangent);
    {
        vec3 t = normalize(normalMat * tangent);
        vec3 n = normalize(normalMat * normal);
        vec3 b = normalize(normalMat * bitangent);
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

        // fork: fixed studio light rig (key, fill, rim), set relative to the camera so
        // the model is always lit from the front-left; plus world up for the sky/ground ambient.
        mat3 camToWorld = transpose(mat3(view));
        fragTangentKeyDir  = itbn * (camToWorld * normalize(vec3(-0.55, 0.60, 0.60)));
        fragTangentFillDir = itbn * (camToWorld * normalize(vec3(0.75, 0.10, 0.45)));
        fragTangentRimDir  = itbn * (camToWorld * normalize(vec3(0.25, 0.55, -0.80)));
        fragTangentUpDir   = itbn * vec3(0.0, 1.0, 0.0);
    }
}