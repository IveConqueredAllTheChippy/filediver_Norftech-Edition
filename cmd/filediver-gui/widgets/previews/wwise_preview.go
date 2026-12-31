package previews

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ebitengine/oto/v3"
	"github.com/oov/audio/resampler"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/soundinfo"
	"github.com/xypwn/filediver/stingray/timpani"
	"github.com/xypwn/filediver/wwise"
)

type wwiseStream struct {
	err                  error
	title                string
	pcmBuf               []byte
	bytesPerSecond       float64
	paused               bool
	playbackPosition     *atomic.Int64 // in bytes
	playbackSliderPos    float32
	playbackSliderActive bool
	startPlaying         bool
	qualityInfoTextItems []string
}

type loadableWwiseStream struct {
	title  string
	events []soundinfo.Event // that play this sound (FORK.md 238)
	banks  []string          // names of the banks these are in, for single sound files (FORK.md 267)
	// set until it is known what plays a single sound file
	findSource func() (events []soundinfo.Event, banks []string, ok bool)
	start      func() // set until loading starts, for sounds only loaded when played
	loaded     atomic.Bool
	cancel     atomic.Bool
	*wwiseStream
}

type WwisePreview struct {
	Title string

	sampleRate int
	otoCtx     *oto.Context
	otoPlayer  *pcmPlayer

	showTimestampMS  bool
	volume           float32
	currentStreamIdx int

	streams  []*loadableWwiseStream
	streamWg sync.WaitGroup
}

func NewWwisePreview(otoCtx *oto.Context, sampleRate int) *WwisePreview {
	return &WwisePreview{
		otoCtx:           otoCtx,
		sampleRate:       sampleRate,
		currentStreamIdx: -1,
		volume:           100,
	}
}

// Delete stops the sound. Since oto v3.4 Player.Close does nothing (the finalizer
// frees the player), so stopping takes a Pause, as in playStreamIndex.
func (pv *WwisePreview) Delete() {
	pv.stopPlayer()
}

func (pv *WwisePreview) ClearStreams() {
	pv.stopPlayer()

	for i := range pv.streams {
		pv.streams[i].cancel.Store(true)
	}
	pv.streamWg.Wait()

	pv.currentStreamIdx = -1
	pv.streams = nil
}

// If streamErr != nil, it will be shown and the wemData will be ignored.
func (pv *WwisePreview) LoadStream(title string, wemData []byte, streamErr error, playWhenDoneLoading bool) {
	pv.load(title, func(canceled func() bool) ([]byte, []string, error) {
		return decodeWemStereoPCM(wemData, pv.sampleRate, canceled)
	}, streamErr, playWhenDoneLoading)
}

// AddTimpaniSound adds a sound of a Helldivers 1 bank. It is only decoded
// when played: some banks hold over a thousand sounds.
func (pv *WwisePreview) AddTimpaniSound(title string, sound timpani.Sound) {
	stream := &loadableWwiseStream{title: title}
	pv.streams = append(pv.streams, stream)
	stream.start = func() {
		stream.start = nil
		pv.startLoading(stream, func(canceled func() bool) ([]byte, []string, error) {
			dec, err := sound.NewDecoder()
			if err != nil {
				return nil, nil, err
			}
			return decodeStereoPCM(timpaniSource{dec}, pv.sampleRate, canceled)
		}, true)
	}
}

type timpaniSource struct{ *timpani.Decoder }

func (s timpaniSource) ChannelLayout() wwise.ChannelLayout {
	return wwise.ChannelLayout(wwise.SpeakerFL | wwise.SpeakerFR)
}

func (pv *WwisePreview) load(title string, decode func(canceled func() bool) ([]byte, []string, error), streamErr error, playWhenDoneLoading bool) {
	loadableStream := &loadableWwiseStream{
		title: title,
	}
	pv.streams = append(pv.streams, loadableStream)
	if streamErr != nil {
		loadableStream.wwiseStream = &wwiseStream{
			title:            title,
			playbackPosition: new(atomic.Int64),
			err:              streamErr,
		}
		loadableStream.loaded.Store(true)
		return
	}

	pv.startLoading(loadableStream, decode, playWhenDoneLoading)
}

func (pv *WwisePreview) startLoading(loadableStream *loadableWwiseStream, decode func(canceled func() bool) ([]byte, []string, error), playWhenDoneLoading bool) {
	pv.streamWg.Add(1)
	go func() {
		strm := &wwiseStream{
			title:            loadableStream.title,
			playbackPosition: new(atomic.Int64),
		}
		defer func() {
			loadableStream.wwiseStream = strm
			loadableStream.loaded.Store(true)
			pv.streamWg.Done()
		}()
		pcm, notes, err := decode(loadableStream.cancel.Load)
		if err != nil {
			strm.err = err
			return
		}
		strm.qualityInfoTextItems = notes
		strm.bytesPerSecond = float64(pv.sampleRate * pcmBytesPerSample)
		strm.pcmBuf = pcm
		strm.startPlaying = playWhenDoneLoading
	}()
}

// decodeWemStereoPCM decodes a .wem to interleaved stereo float32 PCM at
// sampleRate (the player's format). canceled is polled between packets.
// notes lists what was changed for playback (downmix, resampling).
func decodeWemStereoPCM(wemData []byte, sampleRate int, canceled func() bool) (pcmOut []byte, notes []string, err error) {
	wem, err := wwise.OpenWem(bytes.NewReader(wemData))
	if err != nil {
		return nil, nil, fmt.Errorf("loading wwise stream: %w", err)
	}
	return decodeStereoPCM(wem, sampleRate, canceled)
}

// soundSource is a sound being decoded. Decode returns io.EOF at the end.
type soundSource interface {
	Channels() int
	ChannelLayout() wwise.ChannelLayout
	SampleRate() int
	Decode() ([]float32, error)
}

func decodeStereoPCM(wem soundSource, sampleRate int, canceled func() bool) (pcmOut []byte, notes []string, err error) {
	var pcm bytes.Buffer

	chans := wem.Channels()
	layout := wem.ChannelLayout()

	// All active speakers in order
	var speakers []wwise.SpeakerFlag
	for i := 0; i < 64; i++ {
		if (layout>>i)&1 != 0 {
			speakers = append(speakers, 1<<i)
		}
	}

	if chans == 0 {
		return nil, nil, errors.New("expected channel count to be at least 1")
	}

	shouldResample := wem.SampleRate() != sampleRate

	// NOTE: The data for the whole PCM stream is allocated
	// as one array here. This can take up a few 100s of MBs
	// of data for larger audio streams. We should definitely
	// be able to do all steps piece by piece in the loop, but I
	// didn't bother.
	var allSamplesP [2][]float32 // resampler wants planar data

	for {
		if canceled != nil && canceled() {
			return nil, nil, errors.New("canceled")
		}

		samples, err := wem.Decode()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, nil, err
		}
		if len(samples)%chans != 0 {
			return nil, nil, errors.New("expected sample count to be divisible by channel count")
		}

		// Downmix
		if chans == 1 {
			for i := 0; i < len(samples)/chans; i++ {
				allSamplesP[0] = append(allSamplesP[0], samples[i])
				allSamplesP[1] = append(allSamplesP[1], samples[i])
			}
		} else {
			// TODO: Improve downmixing (we're currently
			// just sampling front left and front right speakers).
			for i := 0; i < len(samples)/chans; i++ {
				for j := 0; j < chans && j < len(speakers); j++ {
					switch speakers[j] {
					case wwise.SpeakerFL:
						allSamplesP[0] = append(allSamplesP[0], samples[i*chans+j])
					case wwise.SpeakerFR:
						allSamplesP[1] = append(allSamplesP[1], samples[i*chans+j])
					}
				}
			}
		}
	}

	if len(allSamplesP[0]) != len(allSamplesP[1]) {
		return nil, nil, errors.New("expected both audio channels to have same number of samples")
	}

	if chans > 2 {
		notes = append(notes, fmt.Sprintf("Channel layout truncated from %v to stereo", layout))
	}

	// Resample
	if shouldResample {
		resampledPBuf := [2][]float32{
			make([]float32, len(allSamplesP[0])*sampleRate/wem.SampleRate()),
			make([]float32, len(allSamplesP[1])*sampleRate/wem.SampleRate()),
		}
		resamp := resampler.NewWithSkipZeros(2, wem.SampleRate(), sampleRate, 6)
		for i := 0; i < 2; i++ {
			_, wr := resamp.ProcessFloat32(i, allSamplesP[i], resampledPBuf[i])
			resampledPBuf[i] = resampledPBuf[i][:wr]
		}
		allSamplesP = resampledPBuf
		notes = append(notes, fmt.Sprintf("Resampled from %vHz to %vHz", wem.SampleRate(), sampleRate))
	}

	// Write to PCM
	pcm.Reset()
	pcm.Grow(len(allSamplesP[0]) * pcmBytesPerSample)
	for i := 0; i < len(allSamplesP[0]); i++ {
		for j := 0; j < 2; j++ {
			binary.Write(&pcm, binary.LittleEndian, allSamplesP[j][i])
		}
	}
	return pcm.Bytes(), notes, nil
}

// SetLastStreamEvents tells which events play the stream loaded last.
func (pv *WwisePreview) SetLastStreamEvents(events []soundinfo.Event) {
	if n := len(pv.streams); n > 0 {
		pv.streams[n-1].events = events
	}
}

// SetLastStreamSource gives the stream loaded last a function that finds what plays it; it is
// asked until it knows (FORK.md 267).
func (pv *WwisePreview) SetLastStreamSource(find func() (events []soundinfo.Event, banks []string, ok bool)) {
	if n := len(pv.streams); n > 0 {
		pv.streams[n-1].findSource = find
	}
}

// drawSource draws what plays a single sound file, once it is known.
func (s *loadableWwiseStream) drawSource() {
	if s.findSource != nil {
		events, banks, ok := s.findSource()
		if !ok {
			imgui.TextDisabled("Looking up what plays it...")
			return
		}
		s.events, s.banks, s.findSource = events, banks, nil
	}
	drawSoundEvents(s.events)
	if len(s.banks) == 0 {
		return
	}
	imgui.PushTextWrapPos()
	label := "in " + s.banks[0]
	if n := len(s.banks) - 1; n > 0 {
		label += fmt.Sprintf(" and %d more", n)
	}
	imutils.TextDisabled(label)
	imgui.PopTextWrapPos()
	imutils.SetItemTooltip("Sound banks that play it:\n" + strings.Join(s.banks[:min(len(s.banks), 40)], "\n"))
}

// drawSoundEvents lists the events that play a sound under its name.
func drawSoundEvents(events []soundinfo.Event) {
	const shown = 3
	if len(events) == 0 {
		return
	}
	line := func(e soundinfo.Event) string {
		if d := e.Describe(); d != "" {
			return e.Label() + ": " + d
		}
		return e.Label()
	}
	imgui.BeginGroup()
	imgui.PushTextWrapPos()
	for _, e := range events[:min(len(events), shown)] {
		imutils.TextDisabled(line(e))
	}
	if n := len(events) - shown; n > 0 {
		imgui.TextDisabled(fmt.Sprintf("and %d more", n))
	}
	imgui.PopTextWrapPos()
	imgui.EndGroup()
	if imgui.BeginItemTooltip() {
		imgui.TextUnformatted("Played in game by:")
		for _, e := range events[:min(len(events), 40)] {
			imgui.TextUnformatted(line(e))
		}
		if n := len(events) - 40; n > 0 {
			imgui.TextUnformatted(fmt.Sprintf("and %d more", n))
		}
		imgui.EndTooltip()
	}
}

func (pv *WwisePreview) currentStream() *wwiseStream {
	if pv.currentStreamIdx < 0 ||
		pv.currentStreamIdx >= len(pv.streams) ||
		!pv.streams[pv.currentStreamIdx].loaded.Load() {
		return nil
	}
	return pv.streams[pv.currentStreamIdx].wwiseStream
}

func (pv *WwisePreview) playStreamIndex(idx int) {
	if pv.currentStreamIdx == idx {
		pv.otoPlayer.Play()
		pv.currentStream().paused = false
		return
	}

	pv.stopPlayer()

	stream := pv.streams[idx]
	stream.paused = false
	pv.currentStreamIdx = idx
	pv.otoPlayer = newPCMPlayer(pv.otoCtx, stream.pcmBuf, stream.playbackPosition, 32768)
	pv.updateVolume()
	pv.otoPlayer.Play()
}

// stopPlayer stops and drops the player, if any.
func (pv *WwisePreview) stopPlayer() {
	if pv.otoPlayer != nil {
		pv.otoPlayer.Pause()
		pv.otoPlayer = nil
	}
}

func (pv *WwisePreview) pause() {
	if pv.otoPlayer != nil {
		pv.otoPlayer.Pause()
	}
	if stream := pv.currentStream(); stream != nil {
		stream.paused = true
	}
}

func (pv *WwisePreview) updateVolume() {
	if pv.otoPlayer != nil {
		pv.otoPlayer.setVolume(pv.volume, false)
	}
}

func (pv *WwisePreview) Draw(name string) {
	if imgui.BeginChildStr(name) {
		if pv.Title != "" {
			imgui.TextUnformatted(pv.Title)
		}
		tableSize := imgui.ContentRegionAvail()
		tableSize.Y -= imutils.CheckboxHeight()

		const tableFlags = imgui.TableFlagsResizable | imgui.TableFlagsBorders | imgui.TableFlagsScrollY
		if imgui.BeginTableV("##Streams", 2, tableFlags, tableSize, 0) {
			imgui.TableSetupColumnV("Name", imgui.TableColumnFlagsWidthStretch, 1, 0)
			imgui.TableSetupColumnV("Controls", imgui.TableColumnFlagsWidthStretch, 3, 0)
			imgui.TableSetupScrollFreeze(0, 1)
			imgui.TableHeadersRow()

			for i, stream := range pv.streams {
				imgui.PushIDInt(int32(i))
				imgui.TableNextColumn()
				imutils.CopyableTextf("%v", stream.title)
				stream.drawSource()
				imgui.TableNextColumn()
				if stream.loaded.Load() {
					if stream.err == nil {
						if stream.startPlaying {
							pv.playStreamIndex(i)
							stream.startPlaying = false
						}

						isActionPlay := pv.currentStreamIdx != i || stream.paused // play or pause
						var (
							playIcon  = fnt.I.PlayArrow
							pauseIcon = fnt.I.Pause
						)
						var (
							playBtnID  = imgui.IDStr(playIcon)
							pauseBtnID = imgui.IDStr(playIcon)
						)
						var playPauseIcon string
						if isActionPlay {
							playPauseIcon = playIcon
						} else {
							playPauseIcon = pauseIcon
						}
						ctx := imgui.CurrentContext()
						if pv.currentStreamIdx == i &&
							(!ctx.NavCursorVisible() || ctx.NavId() == playBtnID || ctx.NavId() == pauseBtnID) {
							imgui.SetNextItemShortcut(imgui.KeyChord(imgui.KeySpace))
						}
						if imgui.Button(playPauseIcon) {
							if isActionPlay {
								if pv.currentStreamIdx != i && pv.otoPlayer != nil {
									if err := pv.otoPlayer.seek(0); err != nil {
										log.Println("Error seeking to start position:", err)
									}
								}
								pv.playStreamIndex(i)
							} else {
								pv.pause()
							}
						}
						imgui.SameLine()
						var playTime float32
						if stream.playbackSliderActive {
							playTime = stream.playbackSliderPos
						} else if i == pv.currentStreamIdx {
							playTime = float32(float64(pv.otoPlayer.position()) / stream.bytesPerSecond)
						}
						duration := float32(float64(len(stream.pcmBuf)) / stream.bytesPerSecond)
						imutils.Textf(
							"%v / %v",
							formatPlayerTimeF(playTime, pv.showTimestampMS),
							formatPlayerTimeF(duration, pv.showTimestampMS),
						)
						imgui.SameLine()
						playbackSliderWidth := imgui.ContentRegionAvail().X
						if len(stream.qualityInfoTextItems) > 0 {
							style := imgui.CurrentStyle()
							playbackSliderWidth -= style.ItemSpacing().X + style.FramePadding().X + imgui.CalcTextSize(fnt.I.Info).X
						}
						imgui.SetNextItemWidth(playbackSliderWidth)
						if imgui.SliderFloatV("##Time", &playTime, 0, duration, "", 0) {
							stream.playbackSliderPos = playTime
						}
						stream.playbackSliderActive = imgui.IsItemActive()
						if imgui.IsItemActivated() {
							pv.pause()
						}
						if imgui.IsItemDeactivated() {
							pv.playStreamIndex(i)

							pos := int64(float64(stream.playbackSliderPos) * stream.bytesPerSecond)
							if err := pv.otoPlayer.seek(pos); err != nil {
								log.Println("Error seeking to playback position:", err)
							}
						}
						if len(stream.qualityInfoTextItems) > 0 {
							imgui.SameLine()
							imgui.TextUnformatted(fnt.I.Info)
							imgui.SetNextWindowSize(imutils.SVec2(250, 0))
							if imgui.BeginItemTooltip() {
								imgui.PushTextWrapPos()
								imgui.TextUnformatted("This audio has some inaccuracies in preview mode:")
								for _, item := range stream.qualityInfoTextItems {
									imgui.Bullet()
									imgui.TextUnformatted(item)
								}
								imgui.EndTooltip()
							}
						}
						if i == pv.currentStreamIdx && playTime >= duration {
							pv.pause()
							if err := pv.otoPlayer.seek(0); err != nil {
								log.Println("Error seeking to start position:", err)
							}
						}
					} else {
						imutils.TextError(stream.err)
					}
				} else if stream.start != nil {
					if imgui.Button(fnt.I.PlayArrow) {
						stream.start()
					}
				} else {
					imgui.ProgressBar(-float32(imgui.Time()))
				}
				imgui.PopID()
			}
			imgui.EndTable()
		}
		imgui.Checkbox("Show timestamp milliseconds", &pv.showTimestampMS)
		imgui.SameLine()
		imgui.SetNextItemWidth(100)
		if imgui.SliderFloatV("Volume", &pv.volume, 0, 100, "%.0f%%", imgui.SliderFlagsNoInput) {
			pv.updateVolume()
		}
	}
	imgui.EndChild()
}
