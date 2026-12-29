// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// The small planet balls of the galaxy map. Follows the game's hologram_campaign_unit_standard
// shader: every ordinary planet uses the same little picture (r and g: water and height,
// b: clouds, a: city lights), read at several turns, and differs only in its settings.
struct BallLook {
	vec4 high;   // hologram_color, city_emissive_amount
	vec4 low;    // hologram_color_01, water_opacity
	vec4 water;  // water_color, water_contrast
	vec4 cloud;  // cloud_color, cloud_opacity
	vec4 sun;    // sun_col, cloud_contrast
	vec4 city;   // city_emissive_color, diffuse_intensity
	vec4 tint;   // color_tint, ambient_amount
	vec4 turns;  // uv_rotate_01, uv_rotate_02, water_rotate, cloud_rotate
	vec4 more;   // cloud_speed_u, cloud_speed_v, use_channel_r_for_water, unused
};

const float BALL_PI = 3.14159265358979;
// The ball's axis leans by 45 degrees, as in the game.
const mat3 TO_BALL = mat3(1, 0, 0, 0, 0.7071, -0.7071, 0, 0.7071, 0.7071);

vec2 ballUV(vec3 p) { return vec2(atan(p.y, p.x) / (2.0 * BALL_PI) + 0.5, acos(clamp(p.z, -1.0, 1.0)) / BALL_PI); }

const int EFFECT_BLACK_HOLE = 1, EFFECT_PURPLE = 2, EFFECT_ORANGE = 4, EFFECT_GLITCH = 5;

float contrast(float x, float amount, float power) { return clamp((x * amount - 0.5) * power + 0.5, 0.0, 1.0); }

float hash(float x) { return fract(sin(x) * 43758.5469); }

// gx and gy are the changes of uv to the next pixels, without the jump at the date line.
vec4 turned(sampler2D t, vec2 uv, vec2 gx, vec2 gy, vec2 turn) { return textureGrad(t, uv + turn, gx, gy); }

// Colour of the ball, linear, and how solid it is. n, view and sun are unit vectors in one space.
vec4 ballColor(BallLook s, sampler2D picture, sampler2D noise, vec2 uv, vec2 gx, vec2 gy,
		vec3 n, vec3 view, vec3 sun, float time, int effect, float destruction, float hide, float seed) {
	vec4 sky = turned(picture, uv, gx, gy, vec2(s.turns.w + s.more.x * time, s.more.y * time));
	vec4 sea = turned(picture, uv, gx, gy, vec2(s.turns.z, 0.0));
	vec2 a = turned(picture, uv, gx, gy, vec2(s.turns.x, 0.0)).ga;
	vec2 b = turned(picture, uv, gx, gy, vec2(s.turns.y, 0.0)).ga;

	vec3 ground = mix(s.low.rgb, s.high.rgb, a.x - b.x);
	vec3 water = mix(sea.rgb, sea.rrr, s.more.z) * s.water.rgb;
	vec3 c = mix(water, ground, contrast(sea.g, s.low.w, s.water.w));
	c = mix(c, s.cloud.rgb, contrast(sky.b, s.cloud.w, s.sun.w));

	float day = clamp((dot(n, sun) + 0.05) / 0.95, 0.0, 1.0);
	vec3 lit = c * day * s.city.w * s.sun.rgb;
	c = lit + s.tint.w * max(c - lit, 0.0);

	float rim = max(1.0 - abs(dot(n, view)), 1e-4);
	c += 0.25 * (s.high.rgb + s.low.rgb) * pow(rim, 5.0);
	// A tint other than white also takes the colours out.
	const vec3 LUMA = vec3(0.212, 0.715, 0.072);
	float white = dot(s.tint.rgb, LUMA), keep = 0.64 * white + 0.01;
	c = mix(c, s.tint.rgb, clamp(dot(c, LUMA), 0.0, 1.0) * (1.0 - white) * (1.0 - keep));
	c = c * mix(s.tint.rgb, vec3(1.0), keep) + clamp(a.y - b.y, 0.0, 1.0) * s.high.w * s.city.rgb;

	float solid = 1.0;
	if (effect == EFFECT_PURPLE || effect == EFFECT_ORANGE) { // a dark ball with a breathing rim
		vec3 glow = effect == EFFECT_PURPLE ? vec3(0.5, 0.0, 1.0) : vec3(1.0, 0.6, 0.0);
		float beat = 3.0 + smoothstep(0.0, 1.0, sin(time));
		float edge = pow(rim, beat);
		vec2 q = 0.5 - uv;
		float far = length(q), t = time * (effect == EFFECT_PURPLE ? 0.5 : -0.25);
		vec2 swirl = abs(fract(uv * 2.0 + vec2(cos(t), sin(t)) * far + q * far * 0.5));
		c = edge * glow + textureLod(noise, swirl, 0.0).g * edge * smoothstep(0.0, 1.0, 2.0 * far);
	} else if (effect == EFFECT_BLACK_HOLE) {
		c = sea.b * vec3(0.5, 0.0, 1.0);
	}
	float melt = hide;
	vec3 burn = vec3(1.0);
	if (effect == EFFECT_GLITCH) { // jumps between three colours and pieces of itself
		float beat = hash(floor((hash(floor(time * 1.33) + 99.0) * 1.5 + 0.75) * (time + seed)));
		melt = min(beat, 0.8);
		vec3 g1 = vec3(1.0), g2 = vec3(0.25, 1.0, 0.25), g3 = vec3(0.25, 0.25, 1.0);
		burn = beat < 0.5 ? mix(g1, g2, beat * 2.0) : mix(g2, g3, beat * 2.0 - 1.0);
	}
	if (melt > 0.0) {
		float grain = textureLod(noise, uv, 0.0).r * 10.0;
		solid = clamp(grain - (melt * 12.0 - 2.0), 0.0, 1.0);
		float edge = grain - (melt * 12.0 - 1.0);
		vec3 hot = clamp(3.0 * c * (1.0 - min(edge * edge, 1.0)) - (1.0 - solid), 0.0, 1.0);
		c = (c + 3.0 * melt * hot) * burn;
	}
	// Broken planets glow through cracks where the sea and the clouds' picture meet.
	float crack = sky.g * clamp(sea.g + 0.2 - (1.0 - sea.r), 0.0, 1.0);
	c = mix(c, c * 0.5 + crack * vec3(12.0, 2.0, 0.0), destruction);
	return vec4(c, solid);
}
