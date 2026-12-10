#version 430 core

layout(location = 0) in vec3 inPosition;
layout(location = 4) in vec2 inUV;
layout(location = 7) in mat4 instModel;
layout(location = 14) in uvec4 indices;
layout(location = 15) in vec4 weights;

// fork: the wireframe follows the playing clip like the shaded view (same skinning as object.vert)
#define MAX_BONES 256
layout(shared, binding = 11) uniform BoneMatricesBlock {
    uint animate;
    int debugBone;
    mat4 bones[MAX_BONES];
};

out vec2 UV;

uniform mat4 model;
uniform mat4 projection; // projection*view*model
uniform mat4 view; // projection*view*model

void main() {
    vec4 position = vec4(inPosition, 1.0);
    if (animate != 0) {
        position = bones[indices.x] * vec4(inPosition, 1.0) * weights.x
            + bones[indices.y] * vec4(inPosition, 1.0) * weights.y
            + bones[indices.z] * vec4(inPosition, 1.0) * weights.z
            + bones[indices.w] * vec4(inPosition, 1.0) * weights.w;
        if (abs(position.w - 1.0) > 0.01) {
            // bones without a matrix (all zero, or no weights): keep the bind pose, as object.vert does
            position = vec4(inPosition, 1.0);
        }
    }
    gl_Position = projection * view * model * instModel * position;
    UV = inUV;
}
