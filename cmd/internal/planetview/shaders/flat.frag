#version 430 core
// A flat map: every pixel already knows its place on the globe. Lit straight from above
// everywhere, so the colours are the surface's own.
in vec3 dir;
out vec4 color;

#include "planet.glsl"

void main() {
	Spot q = spotOf(normalize(dir));
	color = vec4(withRegions(planetSurface(q, q.p, q.p, true), q), 1.0);
}
