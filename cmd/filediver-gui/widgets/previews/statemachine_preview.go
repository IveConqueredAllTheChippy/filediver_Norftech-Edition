package previews

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/app/appconfig"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/inspect"
	"github.com/xypwn/filediver/stingray/state_machine"
)

type DisplayMode int32

const (
	AnimationList DisplayMode = iota
	States
	AnimationSelector
	ReadableTree
)

//go:generate go run golang.org/x/tools/cmd/stringer -type=DisplayMode

type layerStateEntry struct {
	triggeringEvent stingray.ThinHash
	// How long should the highlight last when visible (in seconds)
	highlight float32
}

type StateMachinePreview struct {
	*state_machine.StateMachine
	sim             *state_machine.Sim // the walk through the states (FORK.md 172)
	lastSteps       []state_machine.Step
	allVariables    bool // list every variable, not just those the current states read
	queryBuf        string
	shownFiles      []stingray.Hash
	allFiles        []stingray.Hash
	exportFiles     map[stingray.Hash]struct{}
	availableEvents []stingray.ThinHash
	layerStates     []layerStateEntry
	displayMode     DisplayMode
	selection       stingray.Hash
	exportAll       bool

	lookupHash     func(stingray.Hash) string
	lookupThinHash func(stingray.ThinHash) string
	cfg            *appconfig.Config

	tree *InspectPreview // readable tree of the whole state machine
}

func NewStateMachinePreview(cfg *appconfig.Config, lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string) *StateMachinePreview {
	return &StateMachinePreview{
		queryBuf:    "",
		displayMode: AnimationList,
		exportAll:   true,

		lookupHash:     lookupHash,
		lookupThinHash: lookupThinHash,
		cfg:            cfg,
	}
}

func (pv *StateMachinePreview) updateShownFiles() {
	queryMatcher := textutils.NewQuery(pv.queryBuf)
	pv.shownFiles = pv.shownFiles[:0]
	for _, item := range pv.allFiles {
		if queryMatcher.MatchesAny(pv.lookupHash(item), item.String()) {
			pv.shownFiles = append(pv.shownFiles, item)
		}
	}

	slices.SortFunc(pv.shownFiles, func(a, b stingray.Hash) int {
		return strings.Compare(pv.lookupHash(a), pv.lookupHash(b))
	})
}

func (pv *StateMachinePreview) updateAnimationGlob() {
	if len(pv.exportFiles) == len(pv.allFiles) {
		pv.cfg.Animation.InternalGlob = "*"
	} else {
		pv.exportAll = false
	}
	globBuilder := strings.Builder{}
	globBuilder.WriteString("{")
	for i, animation := range slices.Collect(maps.Keys(pv.exportFiles)) {
		if i > 0 {
			globBuilder.WriteString(",")
		}
		globBuilder.WriteString(animation.String())
	}
	globBuilder.WriteString("}")
	pv.cfg.Animation.InternalGlob = globBuilder.String()
}

func (pv *StateMachinePreview) drawAnimationsTable(idx int, state state_machine.State, blend []float32) {
	const tableFlags = imgui.TableFlagsResizable | imgui.TableFlagsBorders | imgui.TableFlagsRowBg
	imgui.PushStyleColorVec4(imgui.ColTableRowBg, *imgui.StyleColorVec4(imgui.ColWindowBg))
	altBg := imgui.NewVec4(0.1, 0.1, 0.1, 0.75)
	imgui.PushStyleColorVec4(imgui.ColTableRowBgAlt, altBg)
	defer imgui.PopStyleColorV(2)
	if imgui.BeginTableV(fmt.Sprintf("##Animation subtable %v", idx), 2, tableFlags, imgui.NewVec2(0, 0), 0) {
		imgui.TableSetupColumnV("Weight", imgui.TableColumnFlagsWidthStretch, 1, 0)
		imgui.TableSetupColumnV("Animation File", imgui.TableColumnFlagsWidthStretch, 3, 0)
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableHeadersRow()

		maxWeight := float32(1.0)
		if len(state.AnimationWeights) > 0 {
			maxWeight = state.AnimationWeights[len(state.AnimationWeights)-1]
		}
		for idx, animation := range state.AnimationHashes {
			animationWeight := float32(1.0)
			if idx < len(state.AnimationWeights) {
				animationWeight = state.AnimationWeights[idx]
				if idx > 0 {
					animationWeight -= state.AnimationWeights[idx-1]
				}
			}
			animationWeight /= maxWeight
			if idx < len(blend) {
				animationWeight = blend[idx]
			}
			imgui.TableNextColumn()
			imutils.Textf("%4.1f", 100*animationWeight)
			imgui.TableNextColumn()
			imgui.PushTextWrapPos()
			widgets.GamefileLinkTextF(
				stingray.NewFileID(animation, stingray.Sum("animation")),
				"%v.animation",
				pv.lookupHash(animation),
			)
		}
		if len(state.AnimationHashes) == 0 {
			imgui.TableNextColumn()
			imgui.Text("N/A")
			imgui.TableNextColumn()
			imgui.Text("<none>")
		}
		imgui.EndTable()
	}
}

const highlightDuration = float32(2.0) // seconds

func lerp(a, b mgl32.Vec4, x float32) mgl32.Vec4 {
	return a.Mul(1.0 - x).Add(b.Mul(x))
}

func fromImgui(a imgui.Vec4) mgl32.Vec4 {
	return mgl32.Vec4{
		a.X,
		a.Y,
		a.Z,
		a.W,
	}
}

func toImgui(a mgl32.Vec4) imgui.Vec4 {
	return imgui.NewVec4(a.Elem())
}

func (pv *StateMachinePreview) drawLayer(idx int, layer state_machine.Layer) {
	current := pv.sim.State(idx)
	if current == nil {
		return
	}
	state := *current
	if len(state.AnimationHashes) == 0 && state.EmitEndEvent.Value == 0 && state.RagdollName.Value == 0 {
		// most machines have many layers that wait in an empty state: one line each
		imgui.PushStyleColorVec4(imgui.ColText, *imgui.StyleColorVec4(imgui.ColTextDisabled))
		imutils.Textf("Layer %v: %v, plays nothing", idx, pv.lookupHash(state.Name))
		imgui.PopStyleColor()
		return
	}
	var childFlags = imgui.ChildFlagsFrameStyle | imgui.ChildFlagsAutoResizeY

	colorActive := fromImgui(*imgui.StyleColorVec4(imgui.ColFrameBgActive))
	colorInactive := fromImgui(*imgui.StyleColorVec4(imgui.ColFrameBg))
	result := *imgui.StyleColorVec4(imgui.ColFrameBg)
	if pv.layerStates[idx].highlight > 0.0 {
		factor := (highlightDuration - pv.layerStates[idx].highlight) / highlightDuration
		result = toImgui(imutils.AnimateToFrom(
			colorInactive, colorActive, factor,
			lerp,
			func(f float32) float32 {
				// Ease out quintic
				return 1.0 - float32(math.Pow(1.0-float64(f), 5.0))
			},
		))
	}
	imgui.PushStyleColorVec4(imgui.ColFrameBg, result)
	defer imgui.PopStyleColor()
	if imgui.BeginChildStrV(fmt.Sprintf("%v %v", state.Name.String(), idx), imgui.NewVec2(0.0, 0.0), childFlags, imgui.WindowFlagsNone) {
		imgui.SeparatorText(fmt.Sprintf("Layer %v, state: %v", idx, pv.lookupHash(state.Name)))
		if pv.layerStates[idx].triggeringEvent.Value != 0x0 {
			imgui.Text("Triggered by")
			imgui.SameLine()
			imutils.CopyableTextf("%v", pv.lookupThinHash(pv.layerStates[idx].triggeringEvent))
		}
		imgui.BeginDisabled()
		imgui.Checkbox("Additive", &state.Additive)
		imgui.SameLine()
		imgui.Checkbox("Loop", &state.Loop)
		imgui.EndDisabled()

		imgui.Text("Animations")
		blend, _ := pv.sim.Weights(current)
		pv.drawAnimationsTable(idx, state, blend)

		imgui.Text("End Event")
		imgui.SameLine()
		if state.EmitEndEvent.Value != 0x0 {
			imutils.CopyableTextf("%v", pv.lookupThinHash(state.EmitEndEvent))
			imgui.SameLine()
			if imgui.SmallButton(fmt.Sprintf("Let it end##end%v", idx)) {
				pv.sendEvent(state.EmitEndEvent)
			}
		} else {
			imgui.Text("<none>")
		}

		imgui.Text("Group ID")
		imgui.SameLine()
		imutils.CopyableTextf("%v", pv.lookupThinHash(state.GroupID))

		if state.RagdollName.Value != 0x0 {
			imgui.Text("Ragdoll Name")
			imgui.SameLine()
			imutils.CopyableTextf("%v", pv.lookupThinHash(state.RagdollName))
		}
	}
	imgui.EndChild()
	if imgui.IsItemVisible() && pv.layerStates[idx].highlight > 0.0 {
		pv.layerStates[idx].highlight -= imgui.CurrentIO().DeltaTime()
	}
}

func (pv *StateMachinePreview) drawStates() {
	if imgui.Button("Reset") {
		pv.Reset()
	}
	imgui.SameLine()
	if imgui.BeginCombo("Send Animation Event", "Choose event...") {
		for _, event := range pv.availableEvents {
			if imgui.SelectableBoolV(pv.eventText(event), false, imgui.SelectableFlagsNone, imgui.NewVec2(0, 0)) {
				pv.sendEvent(event)
				break
			}
		}
		imgui.EndCombo()
	}
	pv.drawVariables()
	if imgui.BeginChildStr("##Layers Child") {
		for _, st := range pv.lastSteps {
			by := ""
			if st.Conditional {
				by = fmt.Sprintf(" (by value %.3g)", st.Value)
			}
			imutils.Textf("%v: layer %v went to %v%v", pv.lookupThinHash(st.Event), st.Layer,
				pv.lookupHash(pv.Layers[st.Layer].States[st.Link.Index].Name), by)
		}
		for idx, layer := range pv.Layers {
			pv.drawLayer(idx, layer)
		}
	}
	imgui.EndChild()
}

// eventText is the event's name and, for one that goes by value, where it leads right now.
func (pv *StateMachinePreview) eventText(event stingray.ThinHash) string {
	text := pv.lookupThinHash(event)
	for i := range pv.Layers {
		st := pv.sim.State(i)
		if st == nil {
			continue
		}
		if _, ok := st.ConditionalTransitions[event]; !ok {
			continue
		}
		step, ok := pv.sim.Peek(i, event)
		if !ok {
			return text + "  (by value: nowhere now)"
		}
		return text + "  (by value: " + pv.lookupHash(pv.Layers[i].States[step.Link.Index].Name) + ")"
	}
	return text
}

// drawVariables shows the variables as numbers to drag: they steer blends and the
// transitions by value.
func (pv *StateMachinePreview) drawVariables() {
	if len(pv.sim.Vars) == 0 || !imgui.CollapsingHeaderTreeNodeFlagsV("Variables###smvars", imgui.TreeNodeFlagsDefaultOpen) {
		return
	}
	imgui.Checkbox("Show all", &pv.allVariables)
	imgui.SetItemTooltip("Off: only the variables that the current states use.")
	used := pv.sim.VariablesInUse()
	height := imgui.FrameHeightWithSpacing()
	rows := 0
	for i := range used {
		if used[i] || pv.allVariables {
			rows++
		}
	}
	if rows == 0 {
		imgui.TextUnformatted("The current states use no variables.")
		return
	}
	if imgui.BeginChildStrV("##smvars", imgui.NewVec2(0, height*float32(min(rows, 8))), imgui.ChildFlagsNone, imgui.WindowFlagsNone) {
		for i := range pv.sim.Vars {
			if !used[i] && !pv.allVariables {
				continue
			}
			name := fmt.Sprint("variable ", i)
			if i < len(pv.AnimationVariableNames) {
				name = pv.lookupThinHash(pv.AnimationVariableNames[i])
			}
			imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.4)
			imgui.DragFloatV(fmt.Sprintf("%v##smvar%v", name, i), &pv.sim.Vars[i], 0.02, 0, 0, "%.2f", 0)
		}
	}
	imgui.EndChild()
}

func warnConfigIssues(enableAnimations bool, glob string) {
	imutils.Textcf(imgui.NewVec4(0.5, 0.5, 0.0, 1.0), "Config Issue(s)!")
	if !enableAnimations {
		imgui.Text("Model -> EnableAnimations must be set to select animations for export")
	}
	if glob != "*" {
		imgui.Text("Animation -> Glob must be * (the default) to select animations for export")
	}
}

func (pv *StateMachinePreview) drawSelectAllForExportCheckbox() {
	imgui.BeginDisabledV(!pv.cfg.Model.EnableAnimations || pv.cfg.Animation.Glob != "*")
	imgui.PushItemFlag(imgui.ItemFlags(imgui.ItemFlagsMixedValue),
		!pv.exportAll && len(pv.exportFiles) > 0)
	if imgui.Checkbox("Select all for export", &pv.exportAll) {
		if pv.exportAll {
			for _, key := range pv.shownFiles {
				pv.exportFiles[key] = struct{}{}
			}
		} else {
			for _, key := range pv.shownFiles {
				delete(pv.exportFiles, key)
			}
		}
		pv.updateAnimationGlob()
	}
	imgui.PopItemFlag()
	imgui.EndDisabled()
	if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
		label := "Select all currently visible animations for export"
		if pv.exportAll {
			label = "Deselect all currently visible animations for export"
		}
		imgui.BeginTooltip()
		if !pv.cfg.Model.EnableAnimations || pv.cfg.Animation.Glob != "*" {
			warnConfigIssues(pv.cfg.Model.EnableAnimations, pv.cfg.Animation.Glob)
		} else {
			imutils.Text(label)
		}
		imgui.EndTooltip()
	}
}

func (pv *StateMachinePreview) drawExportSelectCheckbox(id stingray.Hash) {
	imgui.PushIDStr(id.String() + " checkbox")
	imgui.BeginDisabledV(!pv.cfg.Model.EnableAnimations || pv.cfg.Animation.Glob != "*")
	_, selected := pv.exportFiles[id]
	if imgui.Checkbox("", &selected) {
		if selected {
			pv.exportFiles[id] = struct{}{}
		} else {
			delete(pv.exportFiles, id)
		}
		pv.updateAnimationGlob()
	}
	imgui.EndDisabled()
	if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
		imgui.BeginTooltip()
		if !pv.cfg.Model.EnableAnimations || pv.cfg.Animation.Glob != "*" {
			warnConfigIssues(pv.cfg.Model.EnableAnimations, pv.cfg.Animation.Glob)
		} else {
			imgui.Text("Select for export")
		}
		imgui.EndTooltip()
	}
	imgui.PopID()
	imgui.SameLine()
}

func (pv *StateMachinePreview) drawList() {
	imutils.Textf("Animation Count: %v (%v/%v displayed)", len(pv.allFiles), len(pv.shownFiles), len(pv.allFiles))
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X)
	if imgui.InputTextWithHint("##Search Files", fnt.I.Search+" Filter by hash or string...", &pv.queryBuf, 0, nil) {
		pv.updateShownFiles()
	}

	if pv.displayMode == AnimationSelector {
		pv.drawSelectAllForExportCheckbox()
	} else {
		imgui.Text("Files")
	}
	if imgui.BeginListBoxV("##Files Preview", imgui.NewVec2(-1.0, -1.0)) {
		for _, id := range pv.shownFiles {
			if pv.displayMode == AnimationSelector {
				pv.drawExportSelectCheckbox(id)
			}
			isSelected := id == pv.selection
			if imgui.SelectableBoolV(pv.lookupHash(id), isSelected, imgui.SelectableFlagsSelectOnNav, imgui.NewVec2(0.0, 0.0)) {
				pv.selection = id
			}
			if isSelected {
				imgui.SetItemDefaultFocus()
			}
		}
		imgui.EndListBox()
	}
}

func (pv *StateMachinePreview) Draw(name string) {
	imgui.PushIDStr(name)
	defer imgui.PopID()

	if pv.displayMode != AnimationSelector {
		imgui.SeparatorText("Display Mode")
		imgui.RadioButtonIntPtr("Animation file list", (*int32)(&pv.displayMode), int32(AnimationList))
		imgui.SameLine()
		imgui.RadioButtonIntPtr("State simulation", (*int32)(&pv.displayMode), int32(States))
		imgui.SameLine()
		imgui.RadioButtonIntPtr("Readable tree", (*int32)(&pv.displayMode), int32(ReadableTree))
	}

	if pv.StateMachine == nil {
		imgui.Text("<no state_machine>")
		return
	}

	switch pv.displayMode {
	case AnimationList, AnimationSelector:
		pv.drawList()
	case States:
		pv.drawStates()
	case ReadableTree:
		pv.drawReadableTree()
	}
}

func (pv *StateMachinePreview) sendEvent(event stingray.ThinHash) {
	pv.lastSteps = pv.sim.Send(event)
	for _, st := range pv.lastSteps {
		pv.layerStates[st.Layer] = layerStateEntry{triggeringEvent: event, highlight: highlightDuration}
	}
	pv.updateAvailableEvents()
}

func (pv *StateMachinePreview) updateAvailableEvents() {
	pv.availableEvents = pv.sim.Events()
	slices.SortStableFunc(pv.availableEvents, func(a, b stingray.ThinHash) int {
		return strings.Compare(pv.lookupThinHash(a), pv.lookupThinHash(b))
	})
}

func (pv *StateMachinePreview) Reset() {
	pv.sim.Reset()
	pv.lastSteps = nil
	clear(pv.layerStates)
	pv.updateAvailableEvents()
}

func (pv *StateMachinePreview) Clear() {
	pv.StateMachine = nil
	pv.sim = nil
	pv.lastSteps = nil
	pv.tree = nil
	pv.allFiles = make([]stingray.Hash, 0)
	pv.shownFiles = make([]stingray.Hash, 0)
	pv.exportFiles = make(map[stingray.Hash]struct{})
	pv.availableEvents = make([]stingray.ThinHash, 0)
	pv.selection = stingray.Hash{}
}

func (pv *StateMachinePreview) Load(data *state_machine.StateMachine, name stingray.FileID) {
	pv.Clear()
	pv.StateMachine = data
	pv.sim = state_machine.NewSim(data)
	pv.layerStates = make([]layerStateEntry, len(pv.Layers))
	pv.Reset()
	for _, layer := range pv.Layers {
		for _, state := range layer.States {
			for _, animation := range state.AnimationHashes {
				pv.allFiles = append(pv.allFiles, animation)
			}
		}
	}
	pv.allFiles = slices.Compact(slices.SortedFunc(slices.Values(pv.allFiles), stingray.Hash.Cmp))
	if pv.exportAll {
		for _, path := range pv.allFiles {
			pv.exportFiles[path] = struct{}{}
		}
	}
	pv.updateShownFiles()
}

func (pv *StateMachinePreview) drawReadableTree() {
	if pv.tree == nil {
		lk := inspect.Lookup{
			Hash: func(h stingray.Hash) (string, bool) { s := pv.lookupHash(h); return s, s != h.String() },
			Thin: func(h stingray.ThinHash) (string, bool) { s := pv.lookupThinHash(h); return s, s != h.String() },
		}
		pv.tree = NewInspectPreview()
		pv.tree.Load(&inspect.Report{Readable: inspect.StateMachineNodes(pv.StateMachine, lk)}, [3][]byte{})
	}
	imgui.TextUnformatted("Right-click a line to copy it.")
	pv.tree.drawTree()
}

func (pv *StateMachinePreview) SetMode(mode DisplayMode) {
	pv.displayMode = mode
}

func (pv *StateMachinePreview) GetSelection() stingray.Hash {
	return pv.selection
}
