#version 430 core
out vec4 color;
uniform vec3 back; // screen colour
void main() {
	color = vec4(back, 1.0);
	gl_FragDepth = 1.0;
}
