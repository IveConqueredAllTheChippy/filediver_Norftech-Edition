// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"math"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// Sky backgrounds (FORK.md 72, 279). Helldivers 2 works its mission skies out from each
// planet's settings, so there is no sky picture per planet in the data. The viewport works them
// out too (planet_sky.go), and it can show the game's picture of space and the Stingray
// engine's own sky pictures, which its two shading environments use as skydome_map.

// SkyChoice is one sky the viewport can draw.
type SkyChoice struct {
	Name     string
	Texture  string // texture path in the game data
	Exposure float32
	Hour     SkyHour // not skyPicture: the planet's sky at this hour, or space
}

// SkyChoices are the skies on offer; index 0 is "no sky".
var SkyChoices = []SkyChoice{
	{Name: "Off"},
	{Name: "Planet, day", Hour: SkyDay},
	{Name: "Planet, sunset", Hour: SkySunset},
	{Name: "Planet, night", Hour: SkyNight},
	{Name: "Space", Hour: SkySpace},
	{Name: "Editor sky (dusk, clouds)", Texture: "core/editor_slave/resources/level_resources/sky_neutral_blue", Exposure: 1.2},
	{Name: "Midday (engine sky)", Texture: "core/stingray_renderer/environments/midday/skydome", Exposure: 6},
}

// SkyBackground draws a sky texture behind the 3D preview. One fullscreen triangle.
type SkyBackground struct {
	program     uint32
	vao         uint32
	tex         uint32
	texName     stingray.Hash
	failed      bool
	locInvView  int32
	locTanHalf  int32
	locExposure int32
	locSky      int32
	planet      planetSky
}

func (sky *SkyBackground) init() bool {
	if sky.program != 0 {
		return true
	}
	if sky.failed {
		return false
	}
	prog, err := glutils.CreateProgramFromSources(unitPreviewShaderCode,
		"shaders/background.vert",
		"shaders/sky.frag",
	)
	if err != nil {
		sky.failed = true
		return false
	}
	sky.program = prog
	gl.GenVertexArrays(1, &sky.vao)
	sky.locInvView = gl.GetUniformLocation(prog, gl.Str("invViewRot\x00"))
	sky.locTanHalf = gl.GetUniformLocation(prog, gl.Str("tanHalfFov\x00"))
	sky.locExposure = gl.GetUniformLocation(prog, gl.Str("exposure\x00"))
	sky.locSky = gl.GetUniformLocation(prog, gl.Str("skyMap\x00"))
	return true
}

// texture uploads the chosen sky texture once (again when the choice changes).
func (sky *SkyBackground) texture(ml *MaterialManager, name stingray.Hash) bool {
	if sky.tex != 0 && sky.texName == name {
		return true
	}
	if sky.tex != 0 {
		gl.DeleteTextures(1, &sky.tex)
		sky.tex = 0
	}
	data := ml.textureDataForUpload(name)
	if data.Bounds.Dx() <= 1 {
		return false // not in this data (placeholder texel)
	}
	gl.GenTextures(1, &sky.tex)
	setupTexture(sky.tex, gl.TEXTURE_2D, gl.LINEAR)
	gl.BindTexture(gl.TEXTURE_2D, sky.tex)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	if err := uploadStingrayTexture(sky.tex, gl.TEXTURE_2D, data); err != nil {
		gl.DeleteTextures(1, &sky.tex)
		sky.tex = 0
		return false
	}
	sky.texName = name
	return true
}

// Draw fills the bound framebuffer with the sky seen through view (only its rotation is
// used) at the given vertical field of view and aspect ratio. Call it right after
// clearing; depth is left untouched. air is the planet's, for its skies. Returns false if the sky could not be drawn (no
// shader, or the texture is not in the open game data); the caller keeps its background.
func (sky *SkyBackground) Draw(ml *MaterialManager, choice SkyChoice, view mgl32.Mat4, vfov, aspect float32, air *datalib.SkySetting) bool {
	if choice.Hour != skyPicture && ml != nil {
		return sky.planet.draw(ml, choice.Hour, view, vfov, aspect, air)
	}
	if choice.Texture == "" || ml == nil || !sky.init() || !sky.texture(ml, stingray.Sum(choice.Texture)) {
		return false
	}
	gl.UseProgram(sky.program)
	invRot := view.Mat3().Transpose()
	gl.UniformMatrix3fv(sky.locInvView, 1, false, &invRot[0])
	tanV := float32(math.Tan(float64(vfov) / 2))
	gl.Uniform2f(sky.locTanHalf, tanV*aspect, tanV)
	exposure := choice.Exposure
	if exposure <= 0 {
		exposure = 1
	}
	gl.Uniform1f(sky.locExposure, exposure)
	gl.ActiveTexture(gl.TEXTURE0)
	gl.BindTexture(gl.TEXTURE_2D, sky.tex)
	gl.Uniform1i(sky.locSky, 0)
	drawFullscreenTriangle(sky.vao)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	return true
}

// Delete frees the GL objects.
func (sky *SkyBackground) Delete() {
	sky.planet.delete()
	if sky.tex != 0 {
		gl.DeleteTextures(1, &sky.tex)
		sky.tex = 0
	}
	if sky.program != 0 {
		gl.DeleteProgram(sky.program)
		gl.DeleteVertexArrays(1, &sky.vao)
		sky.program, sky.vao = 0, 0
	}
}
