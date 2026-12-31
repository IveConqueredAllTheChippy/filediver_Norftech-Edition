// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
)

// The planets' skies and space behind the 3D preview (FORK.md 279), drawn by planet_sky.frag.
// The air comes from the game's sky settings; where the sun stands and how bright a night is
// shown are this program's choice.

// SkyHour is the kind of sky a SkyChoice stands for.
type SkyHour int

const (
	skyPicture SkyHour = iota // a sky texture
	SkyDay
	SkySunset
	SkyNight
	SkySpace // the stars and mist of space alone
)

const spaceBackdrop = "content/env_space/space_backdrop/space_backdrop_baked_01"

type planetSky struct {
	program  uint32
	vao      uint32
	uniforms Uniforms
	backdrop uint32
	failed   bool
	noSpace  bool // the open game data has no picture of space
}

func (sky *planetSky) init(ml *MaterialManager) bool {
	if sky.failed {
		return false
	}
	if sky.program == 0 {
		prog, err := glutils.CreateProgramFromSources(unitPreviewShaderCode, "shaders/background.vert", "shaders/planet_sky.frag")
		if err != nil {
			fmt.Printf("[error] planet sky: %v\n", err)
			sky.failed = true
			return false
		}
		sky.program = prog
		sky.uniforms.generate(prog)
		gl.GenVertexArrays(1, &sky.vao)
	}
	if sky.backdrop == 0 && !sky.noSpace {
		if err := sky.loadBackdrop(ml); err != nil {
			fmt.Printf("[warning] no picture of space: %v\n", err)
			sky.noSpace = true
		}
	}
	return true
}

func (sky *planetSky) loadBackdrop(ml *MaterialManager) error {
	img, err := ml.loadDDS(stingray.Sum(spaceBackdrop))
	if err != nil {
		return err
	}
	if len(img.Images) != 6 || img.Info.DXT10Header == nil || img.Info.DXT10Header.DXGIFormat != dds.DXGIFormatR16G16B16A16Float {
		return errors.New("not the six sided picture expected")
	}
	gl.GenTextures(1, &sky.backdrop)
	gl.BindTexture(gl.TEXTURE_CUBE_MAP, sky.backdrop)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	size := img.Bounds()
	for i, side := range img.Images { // Direct3D and OpenGL order and turn the sides alike
		gl.TexImage2D(gl.TEXTURE_CUBE_MAP_POSITIVE_X+uint32(i), 0, gl.RGBA16F, int32(size.Dx()), int32(size.Dy()), 0,
			gl.RGBA, gl.HALF_FLOAT, gl.Ptr(side.MipMaps[0].Raw))
	}
	for _, p := range []uint32{gl.TEXTURE_MIN_FILTER, gl.TEXTURE_MAG_FILTER} {
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP, p, gl.LINEAR)
	}
	for _, p := range []uint32{gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T, gl.TEXTURE_WRAP_R} {
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP, p, gl.CLAMP_TO_EDGE)
	}
	gl.BindTexture(gl.TEXTURE_CUBE_MAP, 0)
	return nil
}

// skyLight is what the shader needs to know of an hour.
type skyLight struct {
	gasTint, dustTint           mgl32.Vec3
	saturation                  float32
	height                      float64 // of the sun or moon, degrees
	power, disc, star, exposure float32
}

func lightAt(hour SkyHour, air *datalib.SkySetting) skyLight {
	switch hour {
	case SkySunset:
		return skyLight{air.RayleighTintHaxSunset, air.MieTintHaxSunset, air.AtmosphereSaturationSunset, 3, 20, 5, 0, 1.2}
	case SkyNight: // star intensities go from 0 to 100
		return skyLight{air.RayleighTintHaxNight, air.MieTintHaxNight, air.AtmosphereSaturationNight, 40, 0.1, 0, air.StarIntensity / 50, 3}
	}
	return skyLight{air.RayleighTintHaxDay, air.MieTintHaxDay, air.AtmosphereSaturationDay, 40, 20, 5, 0, 0.6}
}

func (sky *planetSky) draw(ml *MaterialManager, hour SkyHour, view mgl32.Mat4, vfov, aspect float32, air *datalib.SkySetting) bool {
	if !sky.init(ml) || hour != SkySpace && air == nil {
		return false
	}
	gl.UseProgram(sky.program)
	at := func(name string) int32 {
		if loc, ok := sky.uniforms.locations[name]; ok {
			return loc
		}
		return -1
	}
	number := func(name string, v float32) { gl.Uniform1f(at(name), v) }
	vector := func(name string, v mgl32.Vec3) { gl.Uniform3fv(at(name), 1, &v[0]) }
	invRot := view.Mat3().Transpose()
	gl.UniformMatrix3fv(at("invViewRot"), 1, false, &invRot[0])
	tanV := float32(math.Tan(float64(vfov) / 2))
	gl.Uniform2f(at("tanHalfFov"), tanV*aspect, tanV)
	var screen [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &screen[0])
	number("star_size", 2*tanV/float32(max(screen[3], 1)))
	if hour == SkySpace {
		gl.Uniform1i(at("planet"), 0)
		number("exposure", 1)
	} else {
		l := lightAt(hour, air)
		gl.Uniform1i(at("planet"), 1)
		vector("rayleigh", air.RayleighBeta)
		vector("rayleigh_tint", l.gasTint)
		number("mie", air.MieBeta)
		number("mie_height", max(air.MieHeight, 1))
		vector("mie_tint", l.dustTint)
		number("phase", air.AtmospherePhase)
		number("saturation", l.saturation)
		number("minimum_light", air.AtmosphereMinimumLight)
		up, side := math.Sincos(l.height * math.Pi / 180)
		vector("sun", mgl32.Vec3{float32(side * math.Sin(0.4)), float32(up), float32(side * math.Cos(0.4))})
		number("sun_power", l.power)
		number("disc", l.disc)
		number("stars", l.star)
		number("exposure", l.exposure)
	}
	gl.ActiveTexture(gl.TEXTURE0)
	gl.BindTexture(gl.TEXTURE_CUBE_MAP, sky.backdrop)
	gl.Uniform1i(at("backdrop"), 0)
	drawFullscreenTriangle(sky.vao)
	gl.BindTexture(gl.TEXTURE_CUBE_MAP, 0)
	return true
}

func (sky *planetSky) delete() {
	if sky.program != 0 {
		gl.DeleteProgram(sky.program)
		gl.DeleteVertexArrays(1, &sky.vao)
	}
	if sky.backdrop != 0 {
		gl.DeleteTextures(1, &sky.backdrop)
	}
	*sky = planetSky{}
}
