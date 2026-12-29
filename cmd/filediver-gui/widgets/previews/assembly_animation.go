// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Animated assemblies (Kit Assembler scenes): the base unit plays clips on the preview's
// own player, every other part with a skeleton gets a player of its own (like the seated
// divers), and each part follows its attach node on its parent while that moves: the FRV's
// gun turns with the turret clip, a walker arm follows the body.

import (
	"bytes"
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/unit"
)

// assemblyAnim is the animation state of the assembly in the preview.
type assemblyAnim struct {
	parts   []AssemblyPart
	units   []stingray.FileID                     // per part: its unit
	nodes   []stingray.Hash                       // per part: its key in pv.nodes
	offsets [][2]mgl32.Vec3                       // per part: offset and rotation offset in use
	mounts  []mgl32.Mat4                          // per part: see opticMount
	players map[stingray.FileID]*AnimationPreview // parts but the base, with a skeleton
	forced  map[stingray.FileID]bool              // a clip was played on it
	leader  map[stingray.FileID]partLeader        // parts playing along with another unit
}

// partLeader is the unit whose time a part keeps.
type partLeader struct {
	unit  stingray.FileID
	loops bool // the part's clip repeats while the leader's runs on
}

// AssemblyUnit is one unit of the assembly in the preview.
type AssemblyUnit struct {
	Unit     stingray.Hash
	Label    string
	Skeleton bool // it can play clips
}

// loadAssemblyPart loads a part that is not the base: with its own bone map and player,
// keeping the base's bone map, skeleton and state machine for the preview's own player.
func (pv *UnitPreviewState) loadAssemblyPart(fileID stingray.FileID, mainData, gpuData []byte) error {
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		return err
	}
	saved, savedAnim := pv.boneMap, pv.enableAnimation
	pv.boneMap = nil
	if info.BonesHash.Value != 0 {
		if pv.loadBones(info.BonesHash) != nil {
			pv.boneMap = nil
		}
	}
	partMap := pv.boneMap
	pv.enableAnimation = false
	err = pv.loadUnit(fileID, mainData, gpuData)
	pv.boneMap, pv.enableAnimation = saved, savedAnim
	if err != nil {
		return err
	}
	if len(info.Bones) == 0 || pv.asm == nil {
		return nil
	}
	p := NewAnimationPreview(pv.lookupHash, pv.lookupThinHash, AnimationPreviewOnly)
	p.LoadSkeleton(info, partMap)
	pv.asm.players[fileID] = p
	if pv.objectsStateMachines == nil {
		pv.objectsStateMachines = make(map[stingray.FileID]stingray.FileID)
	}
	pv.objectsStateMachines[fileID] = stingray.NewFileID(info.StateMachine, STATEMACHINE)
	return nil
}

// partPlayer is the player of a unit of the assembly (the preview's own for the base).
func (pv *UnitPreviewState) partPlayer(fileID stingray.FileID) *AnimationPreview {
	if pv.asm == nil {
		return nil
	}
	if len(pv.asm.units) > 0 && fileID == pv.asm.units[0] {
		return pv.animation
	}
	return pv.asm.players[fileID]
}

// forcedAnimate tells whether a unit is animated although it has no state machine (a clip
// was played on it from the Animations window).
func (pv *UnitPreviewState) forcedAnimate(fileID stingray.FileID) bool {
	if pv.forceAnimateRoot && fileID == pv.rootHash {
		return true
	}
	if pv.asm == nil {
		return false
	}
	if pv.forceAnimateRoot && len(pv.asm.units) > 0 && fileID == pv.asm.units[0] {
		return true
	}
	return pv.asm.forced[fileID]
}

// updateAssembly advances the parts' own clips and moves every part to its attach node as
// its parent is posed now.
func (pv *UnitPreviewState) updateAssembly() {
	a := pv.asm
	if a == nil {
		return
	}
	for _, p := range a.players {
		p.Update()
	}
	pv.keepInStep()
	// fork: pose each parent at the current time before reading its attach nodes; they
	// were the previous frame's pose (a part lagged a frame, and a single-frame tile or
	// the first frame after a clip change showed the part where the parent had been)
	posed := map[*AnimationPreview]bool{}
	for i, part := range a.parts {
		if part.Parent < 0 || part.Parent >= i || part.AttachNode.Value == 0 {
			continue
		}
		player := pv.partPlayer(a.units[part.Parent])
		if player == nil {
			continue
		}
		if !posed[player] && player.Loaded() && !player.restPose {
			player.Sample(a.units[part.Parent].Name, mgl32.Ident4())
			posed[player] = true
		}
		m, ok := player.nodeTransform(part.AttachNode)
		if !ok {
			continue
		}
		n, ok := pv.nodes[a.nodes[i]]
		if !ok {
			continue
		}
		n.matrix = partMatrix(m, AssemblyPart{Offset: a.offsets[i][0], RotationOffset: a.offsets[i][1]}).Mul4(a.mounts[i])
		pv.nodes[a.nodes[i]] = n
	}
}

// AssemblyUnits lists the units of the assembly in the preview (base first, each once);
// nil when no assembly is shown.
func (pv *UnitPreviewState) AssemblyUnits() []AssemblyUnit {
	if pv.asm == nil {
		return nil
	}
	var out []AssemblyUnit
	seen := map[stingray.FileID]bool{}
	for i, id := range pv.asm.units {
		if seen[id] {
			continue
		}
		if _, loaded := pv.objects[id]; !loaded {
			continue
		}
		seen[id] = true
		p := pv.partPlayer(id)
		out = append(out, AssemblyUnit{Unit: id.Name, Label: pv.asm.parts[i].Label, Skeleton: p != nil && len(p.skeleton) > 0})
	}
	return out
}

// PartAnimation returns the player of a unit of the assembly shown (the preview's own for
// the base, or for a single unit), nil if it has none.
func (pv *UnitPreviewState) PartAnimation(u stingray.Hash) *AnimationPreview {
	if pv.asm == nil {
		return pv.animation
	}
	p := pv.partPlayer(stingray.NewFileID(u, UNIT))
	if p == nil || len(p.skeleton) == 0 {
		return nil
	}
	return p
}

// PartIsBase tells whether u is the base of the assembly shown (or no assembly is shown).
func (pv *UnitPreviewState) PartIsBase(u stingray.Hash) bool {
	return pv.asm == nil || len(pv.asm.units) == 0 || pv.asm.units[0].Name == u
}

// PlayAnimationOn plays clip h on unit u of the assembly shown (the base: like PlayAnimation).
func (pv *UnitPreviewState) PlayAnimationOn(u stingray.Hash, h stingray.Hash) error {
	if pv.PartIsBase(u) {
		return pv.PlayAnimation(h)
	}
	return pv.PlayBlendOn(u, []stingray.Hash{h}, []float32{1})
}

// PlayBlendOn plays a blend on unit u of the assembly shown (the base: like PlayBlend).
func (pv *UnitPreviewState) PlayBlendOn(u stingray.Hash, hs []stingray.Hash, weights []float32) error {
	if pv.PartIsBase(u) {
		if len(hs) == 1 {
			return pv.PlayAnimation(hs[0])
		}
		return pv.PlayBlend(hs, weights)
	}
	fid := stingray.NewFileID(u, UNIT)
	p := pv.partPlayer(fid)
	if p == nil || len(p.skeleton) == 0 {
		return errors.New("this part has no skeleton to play a clip on")
	}
	if err := pv.loadClips(p, hs, weights); err != nil {
		return err
	}
	pv.asm.forced[fid] = true
	delete(pv.asm.leader, fid) // it has a clip of its own now
	return nil
}

// PlayAlong plays clip h on unit u of the assembly shown in step with unit leader, whose
// transport (time, pause, speed) then drives both. loops: h is a clip that repeats.
func (pv *UnitPreviewState) PlayAlong(u, h, leader stingray.Hash, loops bool) error {
	if pv.PartIsBase(u) || u == leader {
		return errors.New("the base of the assembly leads, it can not play along")
	}
	if err := pv.PlayAnimationOn(u, h); err != nil {
		return err
	}
	if pv.asm.leader == nil {
		pv.asm.leader = map[stingray.FileID]partLeader{}
	}
	pv.asm.leader[stingray.NewFileID(u, UNIT)] = partLeader{stingray.NewFileID(leader, UNIT), loops}
	return nil
}

// StopAlong puts a unit that was playing along back in its rest pose.
func (pv *UnitPreviewState) StopAlong(u stingray.Hash) {
	fid := stingray.NewFileID(u, UNIT)
	if pv.asm == nil {
		return
	}
	if _, ok := pv.asm.leader[fid]; !ok {
		return
	}
	delete(pv.asm.leader, fid)
	if p := pv.partPlayer(fid); p != nil {
		p.play, p.restPose = false, true
	}
}

// PlaysAlong tells whether unit u keeps the time of another unit of the assembly.
func (pv *UnitPreviewState) PlaysAlong(u stingray.Hash) bool {
	if pv.asm == nil {
		return false
	}
	_, ok := pv.asm.leader[stingray.NewFileID(u, UNIT)]
	return ok
}

// AssemblyMounted lists the units of the assembly shown that hang on u, directly or through
// other parts, each once.
func (pv *UnitPreviewState) AssemblyMounted(u stingray.Hash) []stingray.Hash {
	if pv.asm == nil {
		return nil
	}
	var out []stingray.Hash
	on := make([]bool, len(pv.asm.parts)) // part is u or hangs on it (parents come first)
	for i, part := range pv.asm.parts {
		id := pv.asm.units[i].Name
		if id == u {
			on[i] = true
			continue
		}
		if part.Parent >= 0 && part.Parent < i && on[part.Parent] {
			on[i] = true
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// keepInStep gives every part that plays along its leader's time.
func (pv *UnitPreviewState) keepInStep() {
	for u, l := range pv.asm.leader {
		p, lead := pv.partPlayer(u), pv.partPlayer(l.unit)
		if p == nil || lead == nil {
			continue
		}
		p.play = false
		p.loop = lead.loop
		p.restPose = lead.restPose
		p.sampleTime = stepTime(lead.sampleTime, lead.duration, p.duration, l.loops && lead.loop)
	}
}

// stepTime is the time in a clip of length own while its leader's clip of length lead is at
// t: the same time. A clip shorter than its leader's holds its end, or repeats if it loops;
// loops whose lengths are within a tenth of each other run at the same phase instead, so
// they meet at the seam.
func stepTime(t, lead, own float32, loops bool) float32 {
	switch {
	case own <= 0:
		return 0
	case loops && lead > 0 && max(lead, own) <= 1.1*min(lead, own):
		return t / lead * own
	case loops:
		return float32(math.Mod(float64(t), float64(own)))
	}
	return min(t, own)
}

// loadClips loads clip hs[0] (or a blend of hs) into player p and starts it.
func (pv *UnitPreviewState) loadClips(p *AnimationPreview, hs []stingray.Hash, weights []float32) error {
	if len(hs) == 0 || len(hs) != len(weights) {
		return errors.New("no clips")
	}
	var first *animation.Animation
	var b *animBlend
	if len(hs) > 1 {
		b = &animBlend{weights: append([]float32(nil), weights...)}
	}
	for _, h := range hs {
		info, err := pv.readAnimation(h)
		if err != nil {
			return err
		}
		if first == nil {
			first = info
		}
		if b != nil {
			c := NewAnimationPreview(pv.lookupHash, pv.lookupThinHash, AnimationPreviewOnly)
			c.Load(info, stingray.NewFileID(h, ANIMATION))
			b.clips = append(b.clips, c)
		}
	}
	p.Load(first, stingray.NewFileID(hs[0], ANIMATION))
	p.blend = b
	p.sampleTime = 0
	p.play = true
	p.restPose = false
	return nil
}
