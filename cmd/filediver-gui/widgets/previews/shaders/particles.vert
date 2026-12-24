#version 430 core

layout(location = 0) in vec3 position;
layout(location = 1) in vec2 uv;
layout(location = 2) in vec4 color;

uniform mat4 viewProjection;

out vec2 fragUV;
out vec4 fragColor;

void main() {
    fragUV = uv;
    fragColor = color;
    gl_Position = viewProjection * vec4(position, 1.0);
}
