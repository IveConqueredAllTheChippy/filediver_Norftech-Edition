package previews

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/AllenDang/cimgui-go/implot"
	"github.com/go-gl/mathgl/mgl32"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/unit"
)

type Bone struct {
	unit.Bone
	LocalTransform mgl32.Mat4
	TargetIndex    int
	RestLocal      mgl32.Mat4 // fork: bind pose relative to the parent, for nodes no clip animates
	InvRest        mgl32.Mat4 // fork: inverse of the rest pose (Matrix), for nodes the mesh's skeleton map does not bind
	Slot           int        // fork: bone matrix slot (unit.SkinSlots)
}

var speedOptions = []float32{
	0.25,
	0.5,
	0.75,
	0.9,
	1.0,
	1.1,
	1.25,
	1.5,
	1.75,
	2.0,
	3.0,
}

type AnimationDisplayMode uint8

const (
	AnimationController AnimationDisplayMode = iota
	AnimationPreviewOnly
)

type AnimationPreview struct {
	boneCount uint32
	// fork (FORK.md 119): trackOf[i] is the clip track that drives the unit's .bones entry
	// i (-1: none, rest pose) when the clip was made for a sibling skeleton; nil: track i
	trackOf []int
	// fork (FORK.md 123): keySpace[i] is the node whose space the clip keys node i in, when
	// that is not the node's parent (-1: the parent). keySpaceDirty asks SampleMesh to work
	// it out again.
	keySpace      []int
	keySpaceDirty bool
	oldRig        bool // fork (FORK.md 178): the clip was made for an older skeleton
	frameCount    uint32
	duration      float32
	sampleTime    float32
	names         map[uint32]stingray.ThinHash
	tracks        []animation.BoneTracks // fork (FORK.md 172): nil: no clip loaded
	additive      bool
	// fork (FORK.md 173): parts is what the game's states write to the pose when they play
	// the clip; the rest of the clip shows only with allParts
	parts         animation.WriteParts
	allParts      bool
	animationName stingray.Hash

	skeleton     []Bone
	boneMatrices []mgl32.Mat4

	lookupHash     func(stingray.Hash) string
	lookupThinHash func(stingray.ThinHash) string
	displayMode    AnimationDisplayMode

	// Plot options
	play         bool
	loop         bool
	reloaded     bool
	rootMotion   bool
	restPose     bool
	speed        float32
	showAll      bool
	showAllDirty bool
	showTooltip  bool

	blend     *animBlend   // fork: clips of a blend state mixed by weight (animation_control.go)
	globals   []mgl32.Mat4 // fork: each node's transform in unit space at the last Sample (seats)
	globalsOK bool
	skinBinds []map[uint32]mgl32.Mat4 // fork: per skeleton map, its bind matrices by node
	world     []mgl32.Mat4            // fork: each node's posed transform in SampleMesh, before offset
}

func (a *AnimationPreview) resetMatrices() {
	for i := range a.boneMatrices {
		a.boneMatrices[i] = mgl32.Ident4()
	}
}

func (a *AnimationPreview) updateBone(hash stingray.Hash, skeletonIdx, bone int32) {
	if bone == -1 {
		// fork: a node outside the .bones list (vehicle helper and attach nodes) keeps its bind
		// pose; identity collapsed everything under it (FRV bodies sheared, wheels misplaced)
		a.skeleton[skeletonIdx].LocalTransform = a.skeleton[skeletonIdx].RestLocal
		return
	}
	translation, rotation, scale := a.sampleBone(bone)
	rot := rotation.Mat4()
	rest := &a.skeleton[skeletonIdx].Transform
	if a.additive {
		// differences on top of the rest pose, scale too (fork, FORK.md 170)
		translation = translation.Add(rest.Translation)
		rot = rest.Rotation.Mat4().Mul4(rot)
		scale = scale.Add(rest.Scale)
	}
	if !a.allParts {
		if a.parts&animation.WritePosition == 0 {
			translation = rest.Translation
		}
		if a.parts&animation.WriteRotation == 0 {
			rot = rest.Rotation.Mat4()
		}
		if a.parts&animation.WriteScale == 0 {
			scale = rest.Scale
		}
	}
	a.skeleton[skeletonIdx].LocalTransform = mgl32.Translate3D(translation.Elem()).Mul4(rot).Mul4(mgl32.Scale3D(scale.Elem()))
}

func (a *AnimationPreview) getBoneName(idx uint32) string {
	if a.names == nil {
		return fmt.Sprintf("%v", idx)
	}
	var nameHash stingray.ThinHash
	var contains bool
	if nameHash, contains = a.names[idx]; !contains {
		return fmt.Sprintf("%v", idx)
	}
	return a.lookupThinHash(nameHash)
}

func NewAnimationPreview(lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string, mode AnimationDisplayMode) *AnimationPreview {
	boneMatrices := make([]mgl32.Mat4, 0, 256)
	for range 256 {
		boneMatrices = append(boneMatrices, mgl32.Ident4())
	}
	return &AnimationPreview{
		lookupHash:     lookupHash,
		lookupThinHash: lookupThinHash,
		sampleTime:     0.0,
		showAll:        true,
		boneMatrices:   boneMatrices,
		speed:          1.0,
		displayMode:    mode,
		loop:           true,
	}
}

func (a *AnimationPreview) BoneCount() uint32 {
	return a.boneCount
}

func (a *AnimationPreview) Duration() float32 {
	return a.duration
}

func (a *AnimationPreview) Loaded() bool {
	return a.tracks != nil
}

func (a *AnimationPreview) UseRestPose() bool {
	return a.restPose
}

func (a *AnimationPreview) Clear() {
	a.boneCount = 0
	a.skeleton = nil
	a.duration = 0
	a.sampleTime = 0.0
	a.names = nil
	a.tracks = nil
	a.additive = false
	a.play = false
	a.blend = nil
	a.skinBinds = nil // fork: the next unit's meshes must not skin with this one's binds
	a.resetMatrices()
}

func (a *AnimationPreview) LoadSkeleton(info *unit.Info, boneMap map[stingray.ThinHash]uint8) {
	remapped := make([]Bone, len(info.Bones))
	a.names = make(map[uint32]stingray.ThinHash)
	// fork: meshes skin with their skeleton map's bind matrices (see SampleMesh)
	a.skinBinds = info.SkinBinds()
	// fork: nodes missing from .bones get matrix slots of their own (unit.SkinSlots), the
	// same ones the mesh loader gives their vertices
	slots := unit.SkinSlots(info, boneMap)
	for i := range remapped {
		remapped[i].Slot = slots[i]
		remapped[i].Bone.Index = info.Bones[i].Index
		remapped[i].Bone.ParentIndex = info.Bones[i].ParentIndex
		remapped[i].Bone.Matrix = info.Bones[i].Matrix
		remapped[i].InvRest = info.Bones[i].Matrix.Inv()
		remapped[i].Bone.Transform = info.Bones[i].Transform
		remapped[i].Bone.NameHash = info.Bones[i].NameHash
		remapped[i].Bone.Children = slices.Clone(info.Bones[i].Children)
		remapped[i].RestLocal = info.Bones[i].Matrix
		if p := info.Bones[i].ParentIndex; p != info.Bones[i].Index && int(p) < len(info.Bones) {
			remapped[i].RestLocal = info.Bones[p].Matrix.Inv().Mul4(info.Bones[i].Matrix)
		}
		if idx, contains := boneMap[info.Bones[i].NameHash]; contains {
			remapped[i].TargetIndex = int(idx)
			a.names[uint32(remapped[i].TargetIndex)] = remapped[i].NameHash
		} else {
			a.names[uint32(remapped[i].Index)] = remapped[i].NameHash
			remapped[i].TargetIndex = -1
		}
	}
	a.skeleton = remapped
	a.keySpaceDirty = true
}

func (a *AnimationPreview) Update() {
	if a.play {
		a.sampleTime += imgui.CurrentIO().DeltaTime() * a.speed
		if a.loop {
			a.sampleTime = float32(math.Mod(float64(a.sampleTime), float64(max(a.duration, 0.001))))
		} else {
			a.sampleTime = min(a.sampleTime, a.duration)
		}
	}
}

func (a *AnimationPreview) Sample(hash stingray.Hash, offset mgl32.Mat4) []mgl32.Mat4 {
	return a.SampleMesh(hash, offset, -1)
}

// SampleMesh is Sample for a mesh drawn with node matrix offset that uses skeleton map
// skinMap (its header's SkeletonMapIdx; -1: none). fork: the map's bind matrices are in the
// space of the mesh's own vertices, so a bound node's matrix is offset⁻¹ · pose · bind; a
// node the map does not bind keeps the rest pose (offset⁻¹ · pose · rest⁻¹ · offset). From
// 2026-12-08 the diver's mesh space and bind pose differ from its rest pose, and binding
// with the rest pose turned it into noodles.
func (a *AnimationPreview) SampleMesh(hash stingray.Hash, offset mgl32.Mat4, skinMap int) []mgl32.Mat4 {
	var binds map[uint32]mgl32.Mat4
	if skinMap >= 0 && skinMap < len(a.skinBinds) {
		binds = a.skinBinds[skinMap]
	}
	if !a.Loaded() {
		toReturn := make([]mgl32.Mat4, 0, 256)
		for range 256 {
			toReturn = append(toReturn, mgl32.Ident4())
		}
		return toReturn
	}
	if a.keySpaceDirty {
		a.findKeySpaces()
	}
	for idx := range a.skeleton {
		a.updateBone(hash, int32(idx), int32(a.trackFor(idx)))
	}

	if len(a.world) != len(a.skeleton) {
		a.world = make([]mgl32.Mat4, len(a.skeleton))
	}
	var recurse func(int, mgl32.Mat4)
	recurse = func(idx int, parentTransform mgl32.Mat4) {
		if idx >= len(a.skeleton) {
			return
		}
		curr := a.skeleton[idx]
		if idx < len(a.keySpace) && a.keySpace[idx] >= 0 {
			// keyed in an ancestor's space: that ancestor was posed first (depth first)
			parentTransform = a.world[a.keySpace[idx]]
		}
		globalTransform := parentTransform.Mul4(curr.LocalTransform)
		a.world[idx] = globalTransform
		if idx < len(a.globals) {
			a.globals[idx] = offset.Mul4(globalTransform)
		}
		var boneMatrix mgl32.Mat4
		if bind, ok := binds[uint32(idx)]; ok {
			boneMatrix = globalTransform.Mul4(bind)
		} else {
			boneMatrix = globalTransform.Mul4(curr.InvRest.Mul4(offset))
		}
		if curr.Slot >= 0 && curr.Slot < len(a.boneMatrices) {
			a.boneMatrices[curr.Slot] = boneMatrix
		}
		for _, child := range curr.Children {
			recurse(int(child), globalTransform)
		}
	}
	if len(a.globals) != len(a.skeleton) {
		a.globals = make([]mgl32.Mat4, len(a.skeleton))
	}
	recurse(0, offset.Inv())
	a.globalsOK = true

	return a.boneMatrices
}

// SetTrackRemap makes the loaded clip drive .bones entry i with track trackOf[i] (-1 keeps
// the rest pose). Load clears it.
func (a *AnimationPreview) SetTrackRemap(trackOf []int) {
	a.trackOf = trackOf
	a.keySpaceDirty = true
}

func (a *AnimationPreview) Load(info *animation.Animation, name stingray.FileID) {
	a.blend = nil
	a.trackOf = nil
	a.oldRig = false
	a.keySpaceDirty = true
	a.animationName = name.Name
	a.parts = animation.WriteAll
	tracks, err := info.Tracks()
	if err != nil {
		// a key for a bone the clip does not have: LoadAnimation's callers have no way to
		// say so, and the first pose is still good
		tracks, _ = (&animation.Animation{Header: info.Header}).Tracks()
	}
	a.tracks = tracks
	a.boneCount = info.Header.BoneCount
	a.frameCount = uint32(len(info.Entries))
	a.resetMatrices()
	a.duration = info.Header.AnimationLength
	a.reloaded = true
	if math.IsNaN(float64(a.sampleTime)) || !a.loop {
		a.sampleTime = 0.0
	}
	a.additive = info.IsAdditive()
}

// SetWriteParts says which channels the game's states write when they play the loaded clip.
// Load resets it to all of them.
func (a *AnimationPreview) SetWriteParts(p animation.WriteParts) { a.parts = p }

// plotTrack returns the plot points of part i (x, y, z, w) of a track's keys.
func plotTrack(t *animation.Track, i int) []implot.PlotPoint {
	points := make([]implot.PlotPoint, len(t.Keys))
	for k, key := range t.Keys {
		points[k] = implot.NewPlotPoint(float64(key.Time), float64(key.Value[i]))
	}
	return points
}

const frameStep float32 = 0.033

func (a *AnimationPreview) drawControls() {
	imgui.PushFont(imgui.CurrentFont(), imgui.CurrentStyle().FontSizeBase()*2.0)
	playLabel := fnt.I.PlayArrow
	if a.play {
		playLabel = fnt.I.Pause
	}

	timeFormat := time.TimeOnly + ".00"
	if a.duration < 3600 { // 1 hour
		timeFormat = "04:05.00"
	}
	if a.duration < 60 { // 1 minute
		timeFormat = "05.00"
	}

	if imgui.Button(fnt.I.ArrowBackIosNew) {
		a.play = false
		a.sampleTime = min(a.duration, max(0.0, a.sampleTime-frameStep*a.speed))
	}
	if imgui.IsItemHovered() {
		imgui.PushFont(imgui.CurrentFont(), imgui.CurrentStyle().FontSizeBase()*0.5)
		imgui.BeginTooltip()
		imutils.Textf("Rewind the animation by %.3fs", frameStep*a.speed)
		imgui.EndTooltip()
		imgui.PopFont()
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.Stop) {
		a.play = false
		a.sampleTime = 0.0
		a.resetMatrices()
	}
	imgui.SameLine()
	if imgui.Button(playLabel) {
		a.play = !a.play
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.ArrowForwardIos) {
		a.play = false
		a.sampleTime = min(a.duration, max(0.0, a.sampleTime+frameStep*a.speed))
	}
	if imgui.IsItemHovered() {
		imgui.PushFont(imgui.CurrentFont(), imgui.CurrentStyle().FontSizeBase()*0.5)
		imgui.BeginTooltip()
		imutils.Textf("Advance the animation by %.3fs", frameStep*a.speed)
		imgui.EndTooltip()
		imgui.PopFont()
	}
	buttonHeight := imgui.CalcTextSize("").Y + 2*imgui.CurrentStyle().FramePadding().Y
	imgui.PopFont()

	imgui.SameLine()
	cursorPos := imgui.CursorScreenPos()
	cursorPos.Y += buttonHeight / 4
	imgui.SetCursorScreenPos(cursorPos)
	if imgui.BeginComboV("Playback Speed", fmt.Sprintf("%0.2f", a.speed), imgui.ComboFlagsNoArrowButton|imgui.ComboFlagsWidthFitPreview) {
		for _, value := range speedOptions {
			isSelected := value == a.speed
			if imgui.SelectableBoolV(fmt.Sprintf("%0.2f", value), isSelected, imgui.SelectableFlagsNone, imgui.Vec2{}) {
				a.speed = value
			}
			if isSelected {
				imgui.SetItemDefaultFocus()
			}
		}
		imgui.EndCombo()
	}

	imgui.SameLine()
	cursorPos = imgui.CursorScreenPos()
	cursorPos.Y += buttonHeight / 4
	imgui.SetCursorScreenPos(cursorPos)
	imutils.Textf("%v / %v", time.UnixMilli(int64(a.sampleTime*1000)).In(time.UTC).Format(timeFormat), time.UnixMilli(int64(a.duration*1000)).In(time.UTC).Format(timeFormat))

	controlsHintLabel := fnt.I.Info + " Controls"
	labelSize := imgui.CalcTextSize(controlsHintLabel)
	imgui.SameLine()
	availSize := imgui.ContentRegionAvail()
	cursorPos = imgui.CursorScreenPos()
	cursorPos.X += availSize.X - labelSize.X
	cursorPos.Y += buttonHeight / 2
	imgui.SetCursorScreenPos(cursorPos)
	imutils.Text(controlsHintLabel)
	if imgui.IsItemHovered() {
		imgui.BeginTooltip()
		imgui.SeparatorText("Animation Controls")
		imgui.BulletText("Left click: Set animation time")
		imgui.BulletText("Double left click: Reframe keyframe plot")
		imgui.BulletText("Middle click drag: Pan keyframe plot")
		imgui.BulletText("Right click: Plot context menu")
		imgui.EndTooltip()
	}
}

func (a *AnimationPreview) drawPreviewHeader() {
	imgui.SeparatorText(fmt.Sprintf("%v.animation", a.lookupHash(a.animationName)))
	imutils.Textf("Duration: %.2f seconds", a.duration)
	imutils.Textf("Number of bones: %v", a.boneCount)
	imutils.Textf("Number of keyframes: %v", a.frameCount)
	imutils.Textcf(imgui.NewVec4(1.0, 1.0, 1.0, 0.5), "To preview an animation on a model, load a unit file and click the \"Show Animations\" (running figure) button, then select an animation from the list.")
}

func (a *AnimationPreview) Draw(name string) {
	imgui.PushIDStr(name)
	defer imgui.PopID()

	switch a.displayMode {
	case AnimationController:
		a.drawControls()
	case AnimationPreviewOnly:
		a.drawPreviewHeader()
	}

	if a.reloaded {
		a.reloaded = false
		implot.SetNextAxesToFit()
	}
	if implot.BeginPlotV("##Keyframes", imgui.NewVec2(-1.0, -imutils.CheckboxHeight()), implot.FlagsNoBoxSelect) {
		implot.SetupAxesLimits(0.0, float64(a.duration), -10.0, 10.0)
		implot.SetupLegendV(implot.LocationWest, implot.LegendFlagsOutside)
		implot.SetupAxisV(implot.AxisX1, "", implot.AxisFlagsLockMin)

		xRange := implot.GetCurrentPlot().XAxis(0).Range()
		if xRange.Min() != 0.0 {
			xRange.SetMin(0.0)
			implot.GetCurrentPlot().XAxis(0).SetRange(xRange)
		}

		inputMap := implot.GetInputMap()
		inputMap.SetPan(imgui.MouseButtonMiddle)

		if a.displayMode == AnimationController {
			style := implot.GetCurrentContext().Style()
			drawList := implot.GetPlotDrawList()
			// Draw current time on plot
			cursorL := implot.PlotToPixelsdouble(float64(a.sampleTime), 0.0).X
			cursorR := implot.PlotToPixelsdouble(float64(a.sampleTime), 0.0).X + 2.0
			cursorT := implot.GetPlotPos().Y
			cursorB := implot.GetPlotSize().Y + cursorT
			cursorPlotColor := imgui.ColorConvertFloat4ToU32(
				imgui.NewVec4(1.0, 0.5, 0.5, 0.25),
			)
			cursorTopColor := imgui.ColorConvertFloat4ToU32(
				imgui.NewVec4(1.0, 0.5, 0.5, 0.75),
			)
			drawList.AddRectFilled(
				imgui.NewVec2(cursorL, cursorT),
				imgui.NewVec2(cursorR, cursorB),
				cursorPlotColor,
			)
			drawList.AddTriangleFilled(
				imgui.NewVec2(cursorL-(style.PlotPadding().X*0.4), cursorT-(style.PlotPadding().Y*0.75)),
				imgui.NewVec2(cursorR+(style.PlotPadding().X*0.4), cursorT-(style.PlotPadding().Y*0.75)),
				imgui.NewVec2((cursorL+cursorR)/2.0, cursorT),
				cursorTopColor,
			)
		}
		specX := implot.NewSpec()
		specX.SetLineColor(imgui.NewVec4(1.0, 0.0, 0.0, 0.5))
		specX.SetStride(int32(binary.Size(implot.PlotPoint{})))
		specY := implot.NewSpec()
		specY.SetLineColor(imgui.NewVec4(0.0, 1.0, 0.0, 0.5))
		specY.SetStride(int32(binary.Size(implot.PlotPoint{})))
		specZ := implot.NewSpec()
		specZ.SetLineColor(imgui.NewVec4(0.0, 0.0, 1.0, 0.5))
		specZ.SetStride(int32(binary.Size(implot.PlotPoint{})))
		specW := implot.NewSpec()
		specW.SetLineColor(imgui.NewVec4(1.0, 1.0, 1.0, 0.5))
		specW.SetStride(int32(binary.Size(implot.PlotPoint{})))
		for targetIdx := range a.boneCount {
			if !a.Loaded() {
				break
			}
			bone := &a.tracks[targetIdx]
			boneName := a.getBoneName(targetIdx)
			if boneName == "attach_cam_1" {
				// Attach cam 1 has an extreme outlying scale of 50 which skews the entire animation
				// graph when displayed. We can just skip it instead.
				continue
			}

			plotPointsTranslationX := plotTrack(&bone.Position, 0)
			plotPointsTranslationY := plotTrack(&bone.Position, 1)
			plotPointsTranslationZ := plotTrack(&bone.Position, 2)
			plotPointsRotationX := plotTrack(&bone.Rotation, 0)
			plotPointsRotationY := plotTrack(&bone.Rotation, 1)
			plotPointsRotationZ := plotTrack(&bone.Rotation, 2)
			plotPointsRotationW := plotTrack(&bone.Rotation, 3)
			plotPointsScaleX := plotTrack(&bone.Scale, 0)
			plotPointsScaleY := plotTrack(&bone.Scale, 1)
			plotPointsScaleZ := plotTrack(&bone.Scale, 2)

			specX.SetMarker(implot.MarkerCircle)
			specY.SetMarker(implot.MarkerCircle)
			specZ.SetMarker(implot.MarkerCircle)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Translation.X", &plotPointsTranslationX[0].X, &plotPointsTranslationX[0].Y, int32(len(plotPointsTranslationX)), *specX)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Translation.Y", &plotPointsTranslationY[0].X, &plotPointsTranslationY[0].Y, int32(len(plotPointsTranslationY)), *specY)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Translation.Z", &plotPointsTranslationZ[0].X, &plotPointsTranslationZ[0].Y, int32(len(plotPointsTranslationZ)), *specZ)

			specX.SetMarker(implot.MarkerSquare)
			specY.SetMarker(implot.MarkerSquare)
			specZ.SetMarker(implot.MarkerSquare)
			specW.SetMarker(implot.MarkerSquare)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.X", &plotPointsRotationX[0].X, &plotPointsRotationX[0].Y, int32(len(plotPointsRotationX)), *specX)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.Y", &plotPointsRotationY[0].X, &plotPointsRotationY[0].Y, int32(len(plotPointsRotationY)), *specY)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.Z", &plotPointsRotationZ[0].X, &plotPointsRotationZ[0].Y, int32(len(plotPointsRotationZ)), *specZ)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Rotation.W", &plotPointsRotationW[0].X, &plotPointsRotationW[0].Y, int32(len(plotPointsRotationW)), *specW)

			specX.SetMarker(implot.MarkerPlus)
			specY.SetMarker(implot.MarkerPlus)
			specZ.SetMarker(implot.MarkerPlus)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Scale.X", &plotPointsScaleX[0].X, &plotPointsScaleX[0].Y, int32(len(plotPointsScaleX)), *specX)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Scale.Y", &plotPointsScaleY[0].X, &plotPointsScaleY[0].Y, int32(len(plotPointsScaleY)), *specY)
			implot.PlotLinedoublePtrdoublePtrV(boneName+" Scale.Z", &plotPointsScaleZ[0].X, &plotPointsScaleZ[0].Y, int32(len(plotPointsScaleZ)), *specZ)
		}
		if a.showAllDirty {
			a.showAllDirty = false
			plot := implot.GetCurrentContext().CurrentPlot()
			items := plot.Items()
			for i := range items.LegendCount() {
				items.LegendItem(i).SetShow(a.showAll)
			}
			plot.SetItems(items)
		}
		if a.displayMode == AnimationController && imgui.IsMouseDown(imgui.MouseButtonLeft) && implot.IsPlotHovered() {
			mouse := implot.GetPlotMousePos()
			a.sampleTime = min(max(float32(mouse.X), 0.0), a.duration)
		}
		if a.showTooltip && implot.IsPlotHovered() {
			mouse := implot.GetPlotMousePos()

			plot := implot.GetCurrentContext().CurrentPlot()
			items := plot.Items()

			var nearestTranslation mgl32.Vec3 = mgl32.Vec3{
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
			}
			var nearestRotation mgl32.Vec4 = mgl32.Vec4{
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
			}
			var nearestScale mgl32.Vec3 = mgl32.Vec3{
				math.MaxFloat32,
				math.MaxFloat32,
				math.MaxFloat32,
			}

			nearestTranslationNames := [3]string{}
			nearestRotationNames := [4]string{}
			nearestScaleNames := [3]string{}
			nearestTranslationIndices := [3]int32{-1, -1, -1}
			nearestRotationIndices := [4]int32{-1, -1, -1, -1}
			nearestScaleIndices := [3]int32{-1, -1, -1}

			imgui.BeginTooltip()
			imutils.Textf("Time: %.2fs", min(max(float32(mouse.X), 0.0), a.duration))
			var currTranslation, currScale mgl32.Vec3
			var currRotation mgl32.Vec4
			for i := range items.LegendCount() {
				if i%10 == 0 {
					if int(i/10) >= len(a.tracks) {
						break
					}
					bone := &a.tracks[i/10]
					currTranslation = bone.Position.Vec3At(float32(mouse.X))
					currRotation = bone.Rotation.At(float32(mouse.X))
					currScale = bone.Scale.Vec3At(float32(mouse.X))
				}
				if !items.LegendItem(i).Show() {
					continue
				}
				channelIdx := i % 10
				for idx := range 4 {
					if channelIdx < 4 && idx < len(nearestTranslation) && mgl32.Abs(float32(mouse.Y)-currTranslation[idx]) < mgl32.Abs(float32(mouse.Y)-nearestTranslation[idx]) {
						nearestTranslation[idx] = currTranslation[idx]
						nearestTranslationNames[idx] = a.getBoneName(uint32(i / 10))
						nearestTranslationIndices[idx] = channelIdx
					}
					if channelIdx >= 4 && channelIdx < 8 && mgl32.Abs(float32(mouse.Y)-currRotation[idx]) < mgl32.Abs(float32(mouse.Y)-nearestRotation[idx]) {
						nearestRotation[idx] = currRotation[idx]
						nearestRotationNames[idx] = a.getBoneName(uint32(i / 10))
						nearestRotationIndices[idx] = channelIdx
					}
					if channelIdx >= 8 && idx < len(nearestScale) && mgl32.Abs(float32(mouse.Y)-currScale[idx]) < mgl32.Abs(float32(mouse.Y)-nearestScale[idx]) {
						nearestScale[idx] = currScale[idx]
						nearestScaleNames[idx] = a.getBoneName(uint32(i / 10))
						nearestScaleIndices[idx] = channelIdx
					}
				}
			}

			const xyzw = "XYZW"
			for i, idx := range nearestTranslationIndices {
				if idx == -1 {
					continue
				}
				// This doesn't do what I hoped it would do
				// (highlight the hovered channel)
				// items.LegendItem(idx).SetLegendHovered(true)
				imutils.Textf("%v Translation.%v: %.3f", nearestTranslationNames[i], string(xyzw[i]), nearestTranslation[i])
			}
			for i, idx := range nearestRotationIndices {
				if idx == -1 {
					continue
				}
				// items.LegendItem(idx).SetLegendHovered(true)
				imutils.Textf("%v Rotation.%v: %.3f", nearestRotationNames[i], string(xyzw[i]), nearestRotation[i])

			}
			for i, idx := range nearestScaleIndices {
				if idx == -1 {
					continue
				}
				// items.LegendItem(idx).SetLegendHovered(true)
				imutils.Textf("%v Scale.%v: %.3f", nearestScaleNames[i], string(xyzw[i]), nearestScale[i])
			}
			// plot.SetItems(items)
			// implot.GetCurrentContext().SetCurrentPlot(plot)

			imgui.EndTooltip()
		}
		implot.EndPlot()
	}
	label := "Show All Channels"
	if a.showAll {
		label = "Hide All Channels"
	}
	if imgui.Button(label) {
		a.showAll = !a.showAll
		a.showAllDirty = true
	}
	imgui.SameLine()
	imgui.Checkbox("Show Debug Tooltip", &a.showTooltip)
	if imgui.IsItemHovered() {
		imgui.BeginTooltip()
		imgui.Text("Shows the values of the nearest channel at the hovered time in a tooltip.\nMostly useful for debug purposes.")
		imgui.EndTooltip()
	}
	if a.displayMode == AnimationController {
		imgui.SameLine()
		imgui.Checkbox("Rest Pose", &a.restPose)
		imgui.SameLine()
		imgui.Checkbox("Root Motion "+fnt.I.Info, &a.rootMotion)
		if imgui.IsItemHovered() {
			imgui.BeginTooltip()
			imgui.Text("Allows the animation to move the root bone,\ncausing the model to move in 3D space.\nDisabling this makes walk cycles easier to preview.")
			imgui.EndTooltip()
		}
		imgui.SameLine()
		imgui.Checkbox("Loop", &a.loop)
		if a.parts != animation.WriteAll {
			imgui.SameLine()
			imgui.Checkbox("Unused Channels "+fnt.I.Info, &a.allParts)
			if imgui.IsItemHovered() {
				imgui.BeginTooltip()
				imutils.Textf("The game only uses this clip's %v.\nTick to also play what it ignores.", a.parts)
				imgui.EndTooltip()
			}
		}
		if a.oldRig {
			imgui.SameLine()
			imgui.TextDisabled("Converted " + fnt.I.Info)
			if imgui.IsItemHovered() {
				imgui.BeginTooltip()
				imgui.Text("This clip was made for an older skeleton of the unit.\nIt is shown, and exported, converted to the current one.")
				imgui.EndTooltip()
			}
		}
	}
}
