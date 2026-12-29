#version 430 core

out vec2 fragUV;

void main() {
    fragUV = vec2(gl_VertexID & 1, gl_VertexID >> 1) * 2.0;
    gl_Position = vec4(fragUV * 2.0 - 1.0, 0.0, 1.0);
}
