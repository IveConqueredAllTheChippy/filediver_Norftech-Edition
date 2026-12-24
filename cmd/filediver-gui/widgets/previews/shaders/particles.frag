#version 430 core

in vec2 fragUV;
in vec4 fragColor;

uniform sampler2D tex;
// 0: texture, 1: soft dot instead of a texture, 2: colour only
uniform int mode;

out vec4 outColor;

void main() {
    vec4 t = vec4(1.0);
    if (mode == 0) {
        t = texture(tex, fragUV);
    } else if (mode == 1) {
        t.a = 1.0 - smoothstep(0.0, 1.0, length(fragUV * 2.0 - 1.0));
    }
    outColor = t * fragColor;
}
