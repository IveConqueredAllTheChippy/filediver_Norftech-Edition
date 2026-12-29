package animation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
)

func ExtractAnimationJson(ctx *extractor.Context) error {
	r, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}

	anim, err := animation.LoadAnimation(r)
	if err != nil {
		return fmt.Errorf("extract animation json: loading animation failed: %v", err)
	}
	anim.Header.ResolvedHashes = make([]string, 0)
	for _, hash := range anim.Header.Hashes {
		anim.Header.ResolvedHashes = append(anim.Header.ResolvedHashes, ctx.LookupHash(hash))
	}

	anim.Header.ResolvedBeats = make([]animation.Beat, 0)
	for _, beat := range anim.Header.Beats {
		anim.Header.ResolvedBeats = append(anim.Header.ResolvedBeats, animation.Beat{
			TimeStamp: beat.TimeStamp,
			NameHash:  beat.Name,
			Name:      ctx.LookupThinHash(beat.Name),
		})
	}

	text, err := json.Marshal(anim)
	if err != nil {
		return err
	}
	var txtBuf bytes.Buffer
	err = json.Indent(&txtBuf, text, "", "    ")
	if err != nil {
		return err
	}

	out, err := ctx.CreateFile(".animation.json")
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = out.Write(txtBuf.Bytes())
	return err
}

func getTargetNode(doc *gltf.Document, boneInfo *bones.Info, boneIdx uint32, scope map[uint32]bool) (uint32, error) {
	for nodeIdx := range doc.Nodes {
		if scope != nil && !scope[uint32(nodeIdx)] {
			continue
		}
		if doc.Nodes[nodeIdx].Name == boneInfo.NameMap[boneInfo.Hashes[boneIdx]] {
			return uint32(nodeIdx), nil
		}
	}
	return 0, fmt.Errorf("could not find bone %v in document", boneInfo.NameMap[boneInfo.Hashes[boneIdx]])
}

func NameAnimation(ctx *extractor.Context, path stingray.Hash) string {
	animationName := ctx.LookupHash(path)
	if strings.Contains(animationName, "/") {
		pathList := make([]string, 0)
		pathList = append(pathList, filepath.Base(animationName))
		curr := filepath.Dir(animationName)
		for !strings.Contains(filepath.Base(curr), "animation") && len(curr) > len("animation") {
			pathList = append(pathList, filepath.Base(curr))
			curr = filepath.Dir(curr)
		}
		animationParent := filepath.Dir(curr)
		pathList = append(pathList, filepath.Base(curr))
		pathList = append(pathList, filepath.Base(animationParent))
		slices.Reverse(pathList)
		animationName = strings.Join(pathList, "/")
	} else if ctx.IsHD1() && strings.HasPrefix(animationName, "0x") {
		animationName = ctx.HD1ClipName(path)
	}
	return animationName
}

// Options change what AddAnimationOpts writes.
type Options struct {
	// Scope restricts the clip to these nodes (nil: whole document).
	Scope map[uint32]bool
	// Name overrides the animation's name when not empty.
	Name string
	// Parts is what the states that play the clip write to the pose. Channels the game
	// ignores are left out (FORK.md 173).
	Parts animation.WriteParts
	// Additive says that a state adds the clip to a pose, for the rare clip that does not
	// look additive itself (the bomb backpack's spin).
	Additive bool
}

// AddAnimationScoped is AddAnimation restricted to the nodes in scope (nil: whole document),
// so several skeletons with the same bone names can live in one document. name overrides
// the animation's name when not empty.
func AddAnimationScoped(ctx *extractor.Context, doc *gltf.Document, boneInfo *bones.Info, path stingray.Hash, scope map[uint32]bool, name string) (uint32, error) {
	return AddAnimationOpts(ctx, doc, boneInfo, path, Options{Scope: scope, Name: name, Parts: animation.WriteAll})
}

// writeTrack writes one channel. With curves it holds the clip's own keys as a cubic curve,
// which is the curve the engine plays (FORK.md 172). Else it is straight lines: at an even
// rate, or with rate 0 the clip's own keys plus points where the curve bends (FORK.md 179).
// A track without a move is written as its value at the start and the end.
func writeTrack(doc *gltf.Document, track *animation.Track, path gltf.TRSProperty, curves bool, rate int, duration float32, value, slope func(mgl32.Vec4) mgl32.Vec4) *gltf.AnimationSampler {
	if len(track.Keys) == 0 {
		return nil
	}
	var times []float32
	var values []mgl32.Vec4
	interpolation := gltf.InterpolationLinear
	keys, slopes := track.CurveKeys()
	switch {
	case len(keys) == 1:
		times, values = []float32{0}, []mgl32.Vec4{value(keys[0].Value)}
		if duration > 0 {
			times, values = append(times, duration), append(values, values[0])
		}
	case rate > 0:
		for _, k := range track.Resample(rate, duration) {
			times = append(times, k.Time)
			values = append(values, value(k.Value))
		}
	case !curves:
		for _, k := range track.LineKeys() {
			times = append(times, k.Time)
			values = append(values, value(k.Value))
		}
	default:
		interpolation = gltf.InterpolationCubicSpline
		for i, k := range keys {
			d := slope(slopes[i])
			times = append(times, k.Time)
			values = append(values, d, value(k.Value), d)
		}
	}
	input := modeler.WriteAccessor(doc, gltf.TargetNone, times)
	doc.Accessors[input].Min = []float32{times[0]}
	doc.Accessors[input].Max = []float32{times[len(times)-1]}
	var output uint32
	if path == gltf.TRSRotation {
		data := make([][4]float32, len(values))
		for i, v := range values {
			data[i] = v
		}
		output = modeler.WriteAccessor(doc, gltf.TargetNone, data)
	} else {
		data := make([][3]float32, len(values))
		for i, v := range values {
			data[i] = v.Vec3()
		}
		output = modeler.WriteAccessor(doc, gltf.TargetNone, data)
	}
	return &gltf.AnimationSampler{Input: input, Output: output, Interpolation: interpolation}
}

// AddAnimationOpts adds the clip at path to the document.
func AddAnimationOpts(ctx *extractor.Context, doc *gltf.Document, boneInfo *bones.Info, path stingray.Hash, opts Options) (uint32, error) {
	cfg := ctx.Config()

	mainR, err := ctx.Open(stingray.NewFileID(path, stingray.Sum("animation")), stingray.DataMain)
	if err == stingray.ErrFileNotExist {
		return 0, fmt.Errorf("could not find animation %v", path.String())
	}
	if err != nil {
		return 0, fmt.Errorf("could not open animation file %v: %v", path.String(), err)
	}

	animInfo, err := animation.LoadAnimation(mainR)
	if err != nil {
		return 0, fmt.Errorf("could not parse animation file %v: %v", path.String(), err)
	}

	tracks, err := animInfo.Tracks()
	if err != nil {
		return 0, fmt.Errorf("could not read the keys of animation %v: %v", path.String(), err)
	}
	additive := animInfo.IsAdditive() || opts.Additive
	if len(tracks) != len(boneInfo.Hashes) {
		// made for a sibling skeleton: use that one's bone order (FORK.md 119, 173)
		if src := siblingBones(ctx, boneInfo, len(tracks)); src != nil {
			boneInfo = src
		}
	}
	if !additive {
		fromOldRig(doc, boneInfo, tracks, opts.Scope)
		poseInParentSpace(doc, boneInfo, tracks, animInfo.Header.AnimationLength, opts.Scope)
	}

	extras, ok := doc.Extras.(map[string]any)
	if !ok {
		extras = make(map[string]any)
	}
	if cfg.Unit.SampleAnimations {
		extras["frameRate"] = cfg.Unit.AnimationSampleRate
	} else {
		extras["frameRate"] = 30
	}
	doc.Extras = extras
	sampleRate := 0
	if cfg.Unit.SampleAnimations {
		sampleRate = cfg.Unit.AnimationSampleRate
	}

	samplers := make([]*gltf.AnimationSampler, 0)
	channels := make([]*gltf.Channel, 0)
	gltfConvertQuat := mgl32.QuatRotate(mgl32.DegToRad(-90), mgl32.Vec3([3]float32{1, 0, 0}))
	for boneIdx := range uint32(min(len(tracks), len(boneInfo.Hashes))) {
		targetNode, err := getTargetNode(doc, boneInfo, boneIdx, opts.Scope)
		if err != nil {
			// The first game's helmets, capes and bodies play the Helldiver's clips with
			// some of the Helldiver's bones each, so there it is no reason to warn.
			if !ctx.IsHD1() {
				ctx.Warnf("writing gltf animation %v: %v", path.String(), err)
			}
			continue
		}
		// The first Helldivers game calls the root node of its units "root".
		isRoot := doc.Nodes[targetNode].Name == "StingrayEntityRoot" ||
			(ctx.IsHD1() && doc.Nodes[targetNode].Name == "root")

		node := doc.Nodes[targetNode]
		add := func(track *animation.Track, path gltf.TRSProperty, value, slope func(mgl32.Vec4) mgl32.Vec4) {
			if sampler := writeTrack(doc, track, path, cfg.Unit.CubicAnimations, sampleRate, animInfo.Header.AnimationLength, value, slope); sampler != nil {
				channels = append(channels, &gltf.Channel{
					Sampler: gltf.Index(uint32(len(samplers))),
					Target:  gltf.ChannelTarget{Node: gltf.Index(targetNode), Path: path},
				})
				samplers = append(samplers, sampler)
			}
		}
		bone := &tracks[boneIdx]
		written := opts.Parts
		if boneIdx == 0 {
			written &^= animation.WriteScale // the engine keeps the root bone at scale 1
		}
		// Slopes go through the same turn as the values, but not through what is added to them.
		if written&animation.WritePosition != 0 {
			turn := func(v mgl32.Vec4) mgl32.Vec4 {
				if isRoot && !additive {
					return gltfConvertQuat.Rotate(v.Vec3()).Vec4(0)
				}
				return v
			}
			base := mgl32.Vec3(node.Translation).Vec4(0)
			add(&bone.Position, gltf.TRSTranslation, func(v mgl32.Vec4) mgl32.Vec4 {
				if additive {
					return v.Add(base)
				}
				return turn(v)
			}, turn)
		}
		if written&animation.WriteRotation != 0 {
			base := mgl32.QuatIdent()
			if additive {
				base = mgl32.Vec4(node.RotationOrDefault()).Quat()
			} else if isRoot {
				base = gltfConvertQuat
			}
			turn := func(v mgl32.Vec4) mgl32.Vec4 {
				q := base.Mul(v.Quat())
				return q.V.Vec4(q.W)
			}
			add(&bone.Rotation, gltf.TRSRotation, turn, turn)
		}
		if written&animation.WriteScale != 0 {
			base := mgl32.Vec4{}
			if additive {
				base = mgl32.Vec3(node.ScaleOrDefault()).Vec4(0)
			}
			add(&bone.Scale, gltf.TRSScale,
				func(v mgl32.Vec4) mgl32.Vec4 { return v.Add(base) },
				func(v mgl32.Vec4) mgl32.Vec4 { return v })
		}
	}

	beats := make([]animation.Beat, 0)
	for _, rawBeat := range animInfo.Header.Beats {
		beats = append(beats, animation.Beat{
			TimeStamp: rawBeat.TimeStamp,
			Name:      ctx.LookupThinHash(rawBeat.Name),
		})
	}

	animationName := NameAnimation(ctx, path)
	if opts.Name != "" {
		animationName = opts.Name
	}
	animationIdx := uint32(len(doc.Animations))
	doc.Animations = append(doc.Animations, &gltf.Animation{
		Name: animationName,
		Extras: map[string]any{
			"beats": beats,
		},
		Samplers: samplers,
		Channels: channels,
	})
	return animationIdx, nil
}
