// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Riders: diver dummies seated on a unit's attach nodes in the preview, each with its own
// skeleton and clip, following the seat node while the unit's own clip plays (enter, exit,
// gunner...). The preview otherwise has one skeleton per scene; a rider keeps its own bone
// map and player, and its node matrix is the seat's animated transform.

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/extractor/vehicle_scene"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

type rider struct {
	seat    stingray.ThinHash
	node    stingray.Hash   // key in pv.nodes
	obj     stingray.FileID // key in pv.objects
	anim    *AnimationPreview
	boneMap map[stingray.ThinHash]uint8
	door    stingray.ThinHash // where the clip starts or ends if slide isn't 0
	slide   float32           // vehicle_scene.Clip.Slide
}

// Seat transforms of the root unit's skeleton (animated if a clip plays, else bind pose).
func (a *AnimationPreview) nodeTransform(name stingray.ThinHash) (mgl32.Mat4, bool) {
	for i, b := range a.skeleton {
		if b.NameHash != name {
			continue
		}
		if a.Loaded() && !a.restPose && i < len(a.globals) && a.globalsOK {
			return a.globals[i], true
		}
		return b.Matrix, true
	}
	return mgl32.Ident4(), false
}

// AddRider seats a diver (unit avatar, e.g. avatar_helldiver) on the root unit's node seat.
// A second call for the same seat replaces the clip only.
func (pv *UnitPreviewState) AddRider(avatar stingray.Hash, seat stingray.ThinHash, seatName string) error {
	if !pv.AnimationReady() {
		return errors.New("the unit in Preview has no skeleton")
	}
	for _, r := range pv.riders {
		if r.seat == seat {
			return nil
		}
	}
	if _, ok := pv.animation.nodeTransform(seat); !ok {
		return fmt.Errorf("seat %v not found on the unit", seatName)
	}
	avID := stingray.NewFileID(avatar, UNIT)
	mainData, exists, err := pv.getResource(avID, stingray.DataMain)
	if err != nil || !exists {
		return fmt.Errorf("diver unit: %v", errOrMissing(err))
	}
	gpuData, _, err := pv.getResource(avID, stingray.DataGPU)
	if err != nil {
		return fmt.Errorf("diver unit: %v", err)
	}
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		return fmt.Errorf("diver unit: %v", err)
	}
	r := &rider{
		seat: seat,
		node: stingray.Sum("filediver rider node " + seatName),
		obj:  stingray.NewFileID(stingray.Sum("filediver rider "+seatName), UNIT),
	}
	// load the diver with its own bone map, then put the unit's back
	savedMap, savedAnim := pv.boneMap, pv.enableAnimation
	pv.boneMap = nil
	if info.BonesHash.Value != 0 {
		if err := pv.loadBones(info.BonesHash); err != nil {
			pv.boneMap = savedMap
			return err
		}
	}
	r.boneMap = pv.boneMap
	pv.enableAnimation = false // keep the unit's state machine and skeleton
	if pv.riderAlias == nil {
		pv.riderAlias = map[stingray.FileID]stingray.FileID{}
	}
	pv.riderAlias[r.obj] = avID
	// loadUnit resets the mask selector for the unit it loads; keep the base unit's
	// (else its damaged/hidden meshes reappear) and draw the diver with its own defaults.
	masks := pv.saveMaskSelector()
	err = pv.loadUnit(r.obj, mainData, gpuData)
	pv.boneMap, pv.enableAnimation = savedMap, savedAnim
	pv.restoreMaskSelector(masks)
	pv.useOwnMasksFor(r.obj)
	if err != nil {
		return fmt.Errorf("diver unit: %v", err)
	}
	if pv.objectsStateMachines == nil {
		pv.objectsStateMachines = make(map[stingray.FileID]stingray.FileID)
	}
	pv.objectsStateMachines[r.obj] = stingray.NewFileID(info.StateMachine, STATEMACHINE)
	if pv.objectsStateMachines[r.obj].Name.Value == 0 {
		pv.objectsStateMachines[r.obj] = r.obj
	}
	r.anim = NewAnimationPreview(pv.lookupHash, pv.lookupThinHash, AnimationController)
	r.anim.LoadSkeleton(info, r.boneMap)
	r.anim.rootMotion = true // enter / exit clips carry the diver into the seat

	pv.nodes[r.node] = unitPreviewNode{
		name:     "diver | " + seatName,
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: []stingray.FileID{r.obj},
		parent:   pv.rootHash.Name,
	}
	pv.root.children = append(pv.root.children, stingray.NewFileID(r.node, UNIT))
	pv.riders = append(pv.riders, r)
	pv.updateRiders()
	return pv.finalizeObjectMaterials() // else the diver's textures never arrive and it stays black
}

func errOrMissing(err error) error {
	if err != nil {
		return err
	}
	return errors.New("not in this build")
}

// RemoveRiders takes every seated diver out of the preview.
func (pv *UnitPreviewState) RemoveRiders() {
	if len(pv.riders) == 0 {
		return
	}
	drop := map[stingray.Hash]bool{}
	for _, r := range pv.riders {
		drop[r.node] = true
		pv.removeRenderedObject(r.node)
		delete(pv.objectsStateMachines, r.obj)
	}
	kept := pv.root.children[:0]
	for _, c := range pv.root.children {
		if !drop[c.Name] {
			kept = append(kept, c)
		}
	}
	pv.root.children = kept
	pv.riders = nil
}

// Riders lists the seats that have a diver.
func (pv *UnitPreviewState) Riders() []stingray.ThinHash {
	var out []stingray.ThinHash
	for _, r := range pv.riders {
		out = append(out, r.seat)
	}
	return out
}

// PlayRider plays clip h on the diver of seat; restart starts the unit's clip again too,
// so the two play together.
func (pv *UnitPreviewState) PlayRider(seat stingray.ThinHash, h stingray.Hash, restart bool) error {
	for _, r := range pv.riders {
		if r.seat != seat {
			continue
		}
		info, err := pv.readAnimation(h)
		if err != nil {
			return err
		}
		r.anim.Load(info, stingray.NewFileID(h, ANIMATION))
		r.anim.sampleTime = 0
		r.anim.play = true
		if restart {
			pv.animation.sampleTime = 0
			for _, o := range pv.riders {
				o.anim.sampleTime = 0
			}
		}
		return nil
	}
	return errors.New("no diver on that seat")
}

// RiderClip returns the clip a seat's diver plays.
func (pv *UnitPreviewState) RiderClip(seat stingray.ThinHash) stingray.Hash {
	for _, r := range pv.riders {
		if r.seat == seat && r.anim.Loaded() {
			return r.anim.animationName
		}
	}
	return stingray.Hash{}
}

// updateRiders moves each diver to its seat and advances its clip: in step with the unit's
// clip while one plays (so scrubbing the timeline moves both), on its own clock otherwise.
func (pv *UnitPreviewState) updateRiders() {
	for _, r := range pv.riders {
		pv.placeRider(r)
		if !r.anim.Loaded() {
			continue
		}
		main := pv.animation
		if main.Loaded() && !main.restPose {
			t := main.sampleTime
			if t > r.anim.duration {
				if main.loop && r.anim.duration > 0 {
					t = r.anim.duration // hold the last frame until the unit's clip loops
				} else {
					t = r.anim.duration
				}
			}
			r.anim.sampleTime = t
		} else {
			r.anim.Update()
		}
		if r.slide != 0 {
			pv.placeRider(r) // where the clip is now
		}
	}
}

// placeRider puts a diver on the seat, or on the way there.
func (pv *UnitPreviewState) placeRider(r *rider) {
	m, _ := pv.animation.nodeTransform(r.seat)
	if r.slide != 0 {
		if door, ok := pv.animation.nodeTransform(r.door); ok {
			m = vehicle_scene.SlideAt(m, door, r.anim.sampleTime, r.slide)
		}
	}
	n := pv.nodes[r.node]
	n.matrix = m
	pv.nodes[r.node] = n
}

// SlideRider lets the diver on a seat move from door to seat in the first seconds of the
// clip, or the other way if seconds is less than 0. 0 stops that.
func (pv *UnitPreviewState) SlideRider(seat, door stingray.ThinHash, seconds float32) {
	for _, r := range pv.riders {
		if r.seat == seat {
			r.door, r.slide = door, seconds
		}
	}
}

// riderFor returns the rider whose meshes are fileID.
func (pv *UnitPreviewState) riderFor(fileID stingray.FileID) *rider {
	for _, r := range pv.riders {
		if r.obj == fileID {
			return r
		}
	}
	return nil
}

// maskSelector is the visibility mask selector state that loadUnit overwrites.
type maskSelector struct {
	num      uint32
	defaults [64]bool
	selected [64]bool
	shown    [64]int32
	names    [64]string
}

func (pv *UnitPreviewState) saveMaskSelector() maskSelector {
	return maskSelector{num: pv.numUdims, defaults: pv.udimsShownDefault, selected: pv.udimsSelected,
		shown: pv.udimsShown, names: pv.udimNames}
}

func (pv *UnitPreviewState) restoreMaskSelector(m maskSelector) {
	pv.numUdims, pv.udimsShownDefault, pv.udimsSelected = m.num, m.defaults, m.selected
	pv.udimsShown, pv.udimNames = m.shown, m.names
}

// useOwnMasksFor makes one loaded unit draw with its own default visibility masks,
// independent of the mask selector.
func (pv *UnitPreviewState) useOwnMasksFor(id stingray.FileID) {
	st, ok := pv.unitMasks[id]
	if !ok {
		return
	}
	var shown [64]int32
	for i, v := range st.shownDefault {
		if v {
			shown[i] = 1
		}
	}
	if pv.unitUdims == nil {
		pv.unitUdims = map[stingray.FileID]*[64]int32{}
	}
	pv.unitUdims[id] = &shown
}
