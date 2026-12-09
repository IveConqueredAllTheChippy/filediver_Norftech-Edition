// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Control of the unit preview's animation player from outside the preview (the fork's
// Animations window): play a clip by hash, mix the clips of a blend state by weights, and
// read or set the transport (time, speed, loop, root motion).

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
)

// animBlend mixes several clips: each is sampled at the same phase (time / its length), and
// the results are averaged by weight (rotations normalised), like a locomotion blend.
type animBlend struct {
	clips   []*AnimationPreview
	weights []float32
}

func (a *AnimationPreview) Playing() bool           { return a.play }
func (a *AnimationPreview) SetPlaying(p bool)       { a.play = p }
func (a *AnimationPreview) Time() float32           { return a.sampleTime }
func (a *AnimationPreview) SetTime(t float32)       { a.sampleTime = min(max(t, 0), a.duration) }
func (a *AnimationPreview) Speed() float32          { return a.speed }
func (a *AnimationPreview) SetSpeed(s float32)      { a.speed = s }
func (a *AnimationPreview) Loop() bool              { return a.loop }
func (a *AnimationPreview) SetLoop(l bool)          { a.loop = l }
func (a *AnimationPreview) RootMotion() bool        { return a.rootMotion }
func (a *AnimationPreview) SetRootMotion(r bool)    { a.rootMotion = r }
func (a *AnimationPreview) SetRestPose(r bool)      { a.restPose = r }
func (a *AnimationPreview) ClipName() stingray.Hash { return a.animationName }
func (a *AnimationPreview) Blending() bool          { return a.blend != nil }
func (a *AnimationPreview) BlendWeights() []float32 { return a.blendWeights() }
func (a *AnimationPreview) blendWeights() []float32 {
	if a.blend == nil {
		return nil
	}
	return a.blend.weights
}

// SetBlendWeights changes the weights of the blend that is playing.
func (a *AnimationPreview) SetBlendWeights(w []float32) {
	if a.blend != nil && len(w) == len(a.blend.weights) {
		copy(a.blend.weights, w)
	}
}

// sampleBone returns the local transform channels of one bone at the current time.
func (a *AnimationPreview) sampleBone(bone int32) (translation mgl32.Vec3, rotation mgl32.Quat, scale mgl32.Vec3) {
	translation = mgl32.Vec3{0, 0, 0}
	scale = mgl32.Vec3{1, 1, 1}
	rotation = mgl32.QuatIdent()
	if a.blend == nil {
		if channel, ok := a.translations[uint32(bone)]; ok && (a.rootMotion || bone != 0) {
			translation = channel.Sample(a.sampleTime)
		}
		if channel, ok := a.scales[uint32(bone)]; ok {
			scale = channel.Sample(a.sampleTime)
		}
		if channel, ok := a.rotations[uint32(bone)]; ok {
			rotation = channel.Sample(a.sampleTime)
		}
		return
	}
	phase := float32(0)
	if a.duration > 0 {
		phase = a.sampleTime / a.duration
	}
	var total float32
	var tr, sc mgl32.Vec3
	var q mgl32.Quat
	haveT, haveS, haveR := false, false, false
	for i, c := range a.blend.clips {
		w := a.blend.weights[i]
		if w <= 0 {
			continue
		}
		total += w
		t := phase * c.duration
		ct, cs, cr := mgl32.Vec3{0, 0, 0}, mgl32.Vec3{1, 1, 1}, mgl32.QuatIdent()
		if channel, ok := c.translations[uint32(bone)]; ok && (a.rootMotion || bone != 0) {
			ct, haveT = channel.Sample(t), true
		}
		if channel, ok := c.scales[uint32(bone)]; ok {
			cs, haveS = channel.Sample(t), true
		}
		if channel, ok := c.rotations[uint32(bone)]; ok {
			cr, haveR = channel.Sample(t), true
		}
		tr = tr.Add(ct.Mul(w))
		sc = sc.Add(cs.Mul(w))
		if q.Dot(cr) < 0 {
			cr = cr.Scale(-1)
		}
		q = q.Add(cr.Scale(w))
	}
	if total <= 0 {
		return
	}
	if haveT {
		translation = tr.Mul(1 / total)
	}
	if haveS {
		scale = sc.Mul(1 / total)
	}
	if haveR && q.Len() > 1e-6 {
		rotation = q.Normalize()
	}
	return
}

// AnimationReady says whether the unit in the preview has a skeleton to play clips on.
func (pv *UnitPreviewState) AnimationReady() bool {
	return pv.enableAnimation && len(pv.animation.skeleton) > 0
}

// Animation returns the preview's animation player, for transport controls.
func (pv *UnitPreviewState) Animation() *AnimationPreview { return pv.animation }

// RootUnit returns the unit file shown in the preview.
func (pv *UnitPreviewState) RootUnit() stingray.FileID { return pv.rootHash }

func (pv *UnitPreviewState) readAnimation(h stingray.Hash) (*animation.Animation, error) {
	data, exists, err := pv.getResource(stingray.NewFileID(h, ANIMATION), stingray.DataMain)
	if err != nil {
		return nil, fmt.Errorf("loading %v.animation: %v", pv.lookupHash(h), err)
	}
	if !exists {
		return nil, fmt.Errorf("%v.animation does not exist in this build", pv.lookupHash(h))
	}
	return animation.LoadAnimation(bytes.NewReader(data))
}

// PlayAnimation plays clip h on the unit in the preview from the start. It works for clips
// the unit's state machine does not link too, and for units without a state machine.
func (pv *UnitPreviewState) PlayAnimation(h stingray.Hash) error {
	if !pv.AnimationReady() {
		return errors.New("the unit in Preview has no skeleton to play a clip on")
	}
	info, err := pv.readAnimation(h)
	if err != nil {
		return err
	}
	pv.animation.blend = nil
	pv.animation.Load(info, stingray.NewFileID(h, ANIMATION))
	pv.animation.sampleTime = 0
	pv.animation.play = true
	pv.animation.restPose = false
	pv.forceAnimateRoot = true
	return nil
}

// PlayBlend plays the clips hs mixed by weights (one per clip), at a common phase; the
// timeline uses the first clip's length.
func (pv *UnitPreviewState) PlayBlend(hs []stingray.Hash, weights []float32) error {
	if !pv.AnimationReady() {
		return errors.New("the unit in Preview has no skeleton to play a clip on")
	}
	if len(hs) == 0 || len(hs) != len(weights) {
		return errors.New("blend: no clips")
	}
	b := &animBlend{weights: append([]float32(nil), weights...)}
	var first *animation.Animation
	for _, h := range hs {
		info, err := pv.readAnimation(h)
		if err != nil {
			return err
		}
		if first == nil {
			first = info
		}
		c := NewAnimationPreview(pv.lookupHash, pv.lookupThinHash, AnimationPreviewOnly)
		c.Load(info, stingray.NewFileID(h, ANIMATION))
		b.clips = append(b.clips, c)
	}
	pv.animation.Load(first, stingray.NewFileID(hs[0], ANIMATION))
	pv.animation.blend = b
	pv.animation.sampleTime = 0
	pv.animation.play = true
	pv.animation.restPose = false
	pv.forceAnimateRoot = true
	return nil
}
