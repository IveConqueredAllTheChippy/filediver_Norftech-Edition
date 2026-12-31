package previews

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	os_exec "os/exec"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ebitengine/oto/v3"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/bink"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/exec"
)

// VideoSound is a sound that can play along with a video: one of the
// video's own Bink audio tracks, or a Wwise sound found for it (HD2 tools
// fork, FORK.md item 73).
type VideoSound struct {
	Title string
	// Why this sound belongs to the video (shown as a tooltip).
	Note string
	// Bink audio track of the video itself, or -1.
	Track int
	// Why the sound can't be played, if it can't (shown instead of playing).
	Unplayable string
	// For a Wwise sound: returns the .wem data.
	Wem func() ([]byte, error)
	// .wem source id of a Wwise sound, to list each sound once.
	sourceID uint32
}

type BinkPreview struct {
	runner     *exec.Runner
	otoCtx     *oto.Context
	sampleRate int

	header *bink.Header
	// pictures is false for Bink 2: FFmpeg can't decode its picture, so
	// only the timeline and the sound play.
	pictures bool

	// vidWidth/-Height may be less than the source video width/height
	vidWidth  int
	vidHeight int

	vidFrameTime   time.Duration
	vidTotalFrames int
	sliderFrameIdx int32
	bikVideo       []byte
	decoderCtx     context.Context
	decoderCancel  context.CancelFunc
	decoderCmd     *os_exec.Cmd
	decoderDone    chan struct{}
	vidFrame       struct {
		sync.Mutex
		err error
		buf []uint8
		// Number of the next frame to show; the frame on screen is index-1.
		// -1 when the end was reached.
		index        int
		paused       bool
		sliderActive bool
		buffering    bool
	}
	displayedFrameIndex int
	textureID           uint32
	textureRef          imgui.TextureRef // must be kept in sync with textureID

	// Sound
	sounds   []VideoSound
	soundIdx int // index into sounds, -1 = none
	volume   float32
	muted    bool
	audio    *videoAudio

	clock playbackClock

	// FindSounds, if set, looks for sounds of the video elsewhere (Wwise);
	// all widens the search to every sound bank. It runs in the background
	// and reports progress text.
	FindSounds func(videoLength time.Duration, all bool, progress func(string)) []VideoSound
	search     struct {
		sync.Mutex
		gen      int
		running  bool
		all      bool // the last search covered all banks
		status   string
		results  []VideoSound
		ready    bool
		searched bool
	}
}

// videoAudio is one decoded sound, ready to play.
type videoAudio struct {
	loaded  atomic.Bool
	err     error
	notes   []string
	pcm     []byte
	pos     *atomic.Int64
	player  *pcmPlayer
	started bool
}

// playbackClock is the time of the video. While a sound plays, the time is
// where the sound player is; otherwise it is wall-clock time.
type playbackClock struct {
	sync.Mutex
	wallBase  time.Duration
	wallStart time.Time
	running   bool
	audio     *videoAudio // nil: wall clock
	bytesPerS float64
}

func (c *playbackClock) now() time.Duration {
	c.Lock()
	defer c.Unlock()
	if a := c.audio; a != nil && a.player != nil {
		pos := a.player.position()
		if pos < int64(len(a.pcm)) {
			return time.Duration(float64(max(pos, 0)) / c.bytesPerS * float64(time.Second))
		}
		// Sound ended before the video: carry on with the wall clock.
		c.wallBase = time.Duration(float64(len(a.pcm)) / c.bytesPerS * float64(time.Second))
		c.wallStart = time.Now()
		c.audio = nil
		return c.wallBase
	}
	t := c.wallBase
	if c.running {
		t += time.Since(c.wallStart)
	}
	return t
}

func NewBinkPreview(runner *exec.Runner, otoCtx *oto.Context, sampleRate int) *BinkPreview {
	pv := &BinkPreview{
		runner:        runner,
		otoCtx:        otoCtx,
		sampleRate:    sampleRate,
		decoderCancel: func() {},
		volume:        100,
		soundIdx:      -1,
	}
	pv.clock.bytesPerS = float64(sampleRate * pcmBytesPerSample)
	gl.GenTextures(1, &pv.textureID)
	pv.textureRef = *imgui.NewTextureRefTextureID(imgui.TextureID(pv.textureID))
	return pv
}

func (pv *BinkPreview) Delete() {
	pv.Stop()
	gl.DeleteTextures(1, &pv.textureID)
}

// Stop ends playback (picture decoder and sound), e.g. when another file is
// selected.
func (pv *BinkPreview) Stop() {
	_ = pv.stopVideoStream()
	pv.closeAudio()
	pv.clock.Lock()
	pv.clock.running = false
	pv.clock.Unlock()
}

func (pv *BinkPreview) closeAudio() {
	pv.clock.Lock()
	pv.clock.audio = nil
	pv.clock.Unlock()
	if pv.audio != nil && pv.audio.player != nil {
		pv.audio.player.Pause()
	}
	pv.audio = nil
}

// startSoundSearch runs FindSounds in the background; Draw adds the results.
func (pv *BinkPreview) startSoundSearch(all bool) {
	if pv.FindSounds == nil || pv.header == nil {
		return
	}
	find := pv.FindSounds
	length := pv.header.Duration()
	pv.search.Lock()
	pv.search.gen++
	gen := pv.search.gen
	pv.search.running = true
	pv.search.all = all
	pv.search.ready = false
	pv.search.results = nil
	pv.search.status = "Looking for the video's sound in Wwise..."
	pv.search.Unlock()
	go func() {
		res := find(length, all, func(msg string) {
			pv.search.Lock()
			if pv.search.gen == gen {
				pv.search.status = msg
			}
			pv.search.Unlock()
		})
		pv.search.Lock()
		defer pv.search.Unlock()
		if pv.search.gen != gen {
			return
		}
		pv.search.running = false
		pv.search.results = res
		pv.search.ready = true
		pv.search.searched = true
		pv.search.status = ""
	}()
}

// takeSearchResults adds finished search results (UI thread).
func (pv *BinkPreview) takeSearchResults() {
	pv.search.Lock()
	if !pv.search.ready {
		pv.search.Unlock()
		return
	}
	res := pv.search.results
	pv.search.ready = false
	pv.search.results = nil
	pv.search.Unlock()
	var add []VideoSound
	for _, r := range res {
		if !slices.ContainsFunc(pv.sounds, func(s VideoSound) bool { return s.Title == r.Title }) {
			add = append(add, r)
		}
	}
	pv.AddSounds(add)
}

// AddSounds adds sounds found for the video (e.g. Wwise sounds) to the
// sound list. If the video had no sound selected, the first one is picked.
func (pv *BinkPreview) AddSounds(sounds []VideoSound) {
	first := len(pv.sounds)
	pv.sounds = append(pv.sounds, sounds...)
	if pv.soundIdx < 0 {
		for i := first; i < len(pv.sounds); i++ {
			if pv.sounds[i].Unplayable == "" {
				pv.selectSound(i)
				break
			}
		}
	}
}

func (pv *BinkPreview) Load(bikVideo io.Reader, maxVerticalResolution int) error {
	pv.Stop()
	var err error
	pv.bikVideo, err = io.ReadAll(bikVideo)
	if err != nil {
		return fmt.Errorf("read data: %w", err)
	}

	pv.header, err = bink.Parse(pv.bikVideo)
	if err != nil {
		return err
	}
	h := pv.header
	// fork (FORK.md 100): Bink 2 pictures come from the linked decoder, if there is one
	pv.pictures = h.Version == 1 || (h.Version == 2 && bink.OpenBink2 != nil)
	pv.vidFrameTime = h.FrameTime()
	pv.vidWidth, pv.vidHeight = h.Width, h.Height
	pv.vidTotalFrames = h.Frames

	if pv.vidHeight > maxVerticalResolution {
		pv.vidWidth = int(float64(pv.vidWidth) *
			float64(maxVerticalResolution) / float64(pv.vidHeight))
		pv.vidHeight = maxVerticalResolution
	}

	pv.sounds = nil
	pv.soundIdx = -1
	for i, tr := range h.Audio {
		title := "Built-in sound"
		if len(h.Audio) > 1 {
			title = fmt.Sprintf("Built-in sound %v", i+1)
		}
		snd := VideoSound{
			Title: title,
			Note:  fmt.Sprintf("Audio track %v of the video file (%v Hz, %v channels, id %v)", i+1, tr.SampleRate, tr.Channels(), tr.ID),
			Track: i,
		}
		if h.Version == 2 {
			// Bink 2 files carry "Bink Audio 2", a changed bitstream that
			// FFmpeg's Bink audio decoder reads as noise.
			snd.Title += " (can't decode)"
			snd.Unplayable = "This is Bink Audio 2 (the audio of Bink 2 videos). FFmpeg only decodes the older Bink Audio, so it can't be played here yet. Export the .bk2 and use RAD Video Tools to hear it."
		}
		pv.sounds = append(pv.sounds, snd)
	}

	pv.vidFrame.Lock()
	pv.vidFrame.buf = make([]uint8, pv.vidWidth*pv.vidHeight*4)
	pv.vidFrame.paused = false
	pv.vidFrame.err = nil
	pv.vidFrame.index = 0
	pv.vidFrame.Unlock()
	pv.displayedFrameIndex = -2

	if pv.pictures {
		gl.BindTexture(gl.TEXTURE_2D, pv.textureID)
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA, int32(pv.vidWidth), int32(pv.vidHeight), 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
		gl.BindTexture(gl.TEXTURE_2D, 0)
	}

	for i, snd := range pv.sounds {
		if snd.Unplayable == "" {
			pv.selectSound(i)
			break
		}
	}
	pv.search.Lock()
	pv.search.gen++ // drop results of a search for the previous video
	pv.search.running = false
	pv.search.ready = false
	pv.search.searched = false
	pv.search.status = ""
	pv.search.Unlock()
	if err := pv.reloadVideoStream(0); err != nil {
		return err
	}
	pv.startSoundSearch(false)
	return nil
}

// selectSound switches to sound i (-1: none) and starts decoding it in the
// background. The video keeps playing on the wall clock meanwhile.
func (pv *BinkPreview) selectSound(i int) {
	pv.closeAudio()
	pv.soundIdx = i
	if i < 0 || i >= len(pv.sounds) {
		pv.soundIdx = -1
		return
	}
	a := &videoAudio{pos: new(atomic.Int64)}
	pv.audio = a
	snd := pv.sounds[i]
	data, h, runner, sampleRate := pv.bikVideo, pv.header, pv.runner, pv.sampleRate
	go func() {
		defer a.loaded.Store(true)
		if snd.Unplayable != "" {
			a.err = errors.New(snd.Unplayable)
			return
		}
		if snd.Track >= 0 {
			a.pcm, a.err = decodeBinkAudio(runner, data, h, snd.Track, sampleRate)
			return
		}
		if snd.Wem == nil {
			a.err = errors.New("no sound data")
			return
		}
		wem, err := snd.Wem()
		if err != nil {
			a.err = err
			return
		}
		a.pcm, a.notes, a.err = decodeWemStereoPCM(wem, sampleRate, nil)
	}()
}

// decodeBinkAudio decodes one audio track of a Bink 1 or 2 video to stereo
// float32 PCM at sampleRate. The track is first copied into an audio-only
// Bink 1 container (package bink), which FFmpeg can read for both versions.
func decodeBinkAudio(runner *exec.Runner, data []byte, h *bink.Header, track, sampleRate int) ([]byte, error) {
	container, err := bink.AudioOnly(data, h, track, 0)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := runner.Run(
		"ffmpeg",
		&out,
		bytes.NewReader(container),
		"-v", "error",
		"-f", "bink",
		"-i", "-",
		"-map", "0:a:0",
		"-f", "f32le",
		"-ac", "2",
		"-ar", fmt.Sprint(sampleRate),
		"-",
	); err != nil {
		return nil, fmt.Errorf("decode sound: %w", err)
	}
	return out.Bytes(), nil
}

// startAudioIfReady hooks a finished sound up to the player at the
// current video time.
func (pv *BinkPreview) startAudioIfReady() {
	a := pv.audio
	if a == nil || a.started || !a.loaded.Load() {
		return
	}
	a.started = true
	if a.err != nil || len(a.pcm) == 0 {
		return
	}
	t := pv.clock.now()
	a.player = newPCMPlayer(pv.otoCtx, a.pcm, a.pos, 16384)
	pv.updateVolume()
	pv.clock.Lock()
	running := pv.clock.running
	pv.clock.Unlock()
	pv.seekAudio(t)
	if running {
		a.player.Play()
	}
}

// seekAudio moves the sound to time t and makes it the clock if it
// reaches that far.
func (pv *BinkPreview) seekAudio(t time.Duration) {
	a := pv.audio
	pv.clock.Lock()
	defer pv.clock.Unlock()
	pv.clock.wallBase = t
	pv.clock.wallStart = time.Now()
	pv.clock.audio = nil
	if a == nil || a.player == nil {
		return
	}
	pos := int64(t.Seconds() * pv.clock.bytesPerS)
	if pos >= int64(len(a.pcm)) {
		a.player.Pause()
		return
	}
	if err := a.player.seek(pos); err != nil {
		a.err = err
		return
	}
	pv.clock.audio = a
}

func (pv *BinkPreview) setPaused(paused bool) {
	pv.vidFrame.Lock()
	pv.vidFrame.paused = paused
	pv.vidFrame.Unlock()
	t := pv.clock.now()
	pv.clock.Lock()
	pv.clock.wallBase = t
	pv.clock.wallStart = time.Now()
	pv.clock.running = !paused
	audio := pv.clock.audio
	pv.clock.Unlock()
	if audio != nil && audio.player != nil {
		if paused {
			audio.player.Pause()
		} else {
			audio.player.Play()
		}
	}
}

func (pv *BinkPreview) updateVolume() {
	if pv.audio != nil && pv.audio.player != nil {
		pv.audio.player.setVolume(pv.volume, pv.muted)
	}
}

func (pv *BinkPreview) stopVideoStream() error {
	if pv.decoderCmd == nil && pv.decoderDone != nil { // fork (FORK.md 100): in-process Bink 2 decoder
		pv.decoderCancel() // also when the loop ended on its own: frees the context
		<-pv.decoderDone
		pv.decoderDone = nil
		return nil
	}
	if pv.decoderCmd != nil {
		select {
		case <-pv.decoderDone: // ended on its own: cancel only after Wait, or Wait reports the cancel
			defer pv.decoderCancel()
		default:
			pv.decoderCancel()
			<-pv.decoderDone
		}
		defer func() { pv.decoderCmd, pv.decoderDone = nil, nil }()
		if err := pv.decoderCmd.Wait(); err != nil {
			_, isExitErr := err.(*os_exec.ExitError)
			if !isExitErr {
				return fmt.Errorf("waiting for decoder process to finish: %w", err)
			}
		}
	}
	return nil
}

// reloadVideoStream restarts playback at frame seekFrames: the sound seeks
// at once, the picture decoder (FFmpeg for Bink 1, the linked decoder for Bink 2)
// restarts there.
func (pv *BinkPreview) reloadVideoStream(seekFrames int) error {
	if err := pv.stopVideoStream(); err != nil {
		return err
	}

	pv.vidFrame.Lock()
	pv.vidFrame.err = nil
	pv.vidFrame.index = seekFrames
	paused := pv.vidFrame.paused
	pv.vidFrame.Unlock()

	t := time.Duration(seekFrames) * pv.vidFrameTime
	pv.seekAudio(t)
	pv.clock.Lock()
	pv.clock.running = !paused
	pv.clock.Unlock()
	if a := pv.audio; a != nil && a.player != nil {
		if paused {
			a.player.Pause()
		} else if pv.clock.audio != nil {
			a.player.Play()
		}
	}

	if !pv.pictures {
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	decoderDone := make(chan struct{})

	pv.decoderCtx, pv.decoderCancel = ctx, cancel
	pv.decoderDone = decoderDone

	var vidR io.Reader
	closeDecoder := func() {}
	if pv.header.Version == 2 {
		// fork (FORK.md 100): Bink 2 pictures from the linked decoder, in this process
		dec, err := bink.OpenBink2(pv.bikVideo)
		if err != nil {
			cancel()
			pv.decoderDone = nil
			return fmt.Errorf("open Bink 2 decoder: %w", err)
		}
		fr, err := bink.NewFrameReader(dec, pv.vidWidth, pv.vidHeight, seekFrames)
		if err != nil {
			dec.Close()
			cancel()
			pv.decoderDone = nil
			return fmt.Errorf("open Bink 2 frame reader: %w", err)
		}
		fr.SetContext(ctx) // a new seek stops the dropping of frames before this one
		vidR, closeDecoder = fr, dec.Close
	} else {
		r, err := pv.startFFmpegPictures(seekFrames, t)
		if err != nil {
			cancel()
			pv.decoderDone = nil
			return err
		}
		vidR = r
	}
	pv.startFrameLoop(ctx, decoderDone, vidR, closeDecoder)
	return nil
}

// startFFmpegPictures starts FFmpeg decoding the (Bink 1) pictures from frame seekFrames
// (time t) and gives its RGBA output.
func (pv *BinkPreview) startFFmpegPictures(seekFrames int, t time.Duration) (io.Reader, error) {
	// The input is a pipe, so FFmpeg can't seek in it: -ss after -i
	// decodes from the start and drops frames before the target.
	args := []string{"-f", "bink", "-i", "-"}
	if seekFrames > 0 {
		args = append(args, "-ss", fmt.Sprint(t.Seconds()))
	}
	args = append(args,
		"-map", "0:v:0",
		"-f", "rawvideo",
		"-vf", fmt.Sprintf("scale=%v:%v", pv.vidWidth, pv.vidHeight),
		"-pix_fmt", "rgba",
		"-",
	)
	cmd, err := pv.runner.Cmd(pv.decoderCtx, "ffmpeg", args...)
	if err != nil {
		return nil, fmt.Errorf("create ffmpeg command: %w", err)
	}
	cmd.Stdin = bytes.NewReader(pv.bikVideo)
	vidR, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("run ffmpeg output pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg command: %w", err)
	}
	pv.decoderCmd = cmd
	return vidR, nil
}

// startFrameLoop reads RGBA frames from vidR in step with the clock until ctx ends or the
// frames run out, then calls closeDecoder and signals decoderDone.
func (pv *BinkPreview) startFrameLoop(ctx context.Context, decoderDone chan struct{}, vidR io.Reader, closeDecoder func()) {
	// Local copies for thread safety
	bytesPerFrame := pv.vidWidth * pv.vidHeight * 4
	frameTime := pv.vidFrameTime
	totalFrames := pv.vidTotalFrames

	go func() {
		defer func() { decoderDone <- struct{}{} }()
		defer closeDecoder()
		vidRBuffered := bufio.NewReaderSize(vidR, bytesPerFrame*2)
		scratch := make([]byte, bytesPerFrame)
		isFirstFrameRead := false
		poll := min(frameTime/4, 5*time.Millisecond)

		for ctx.Err() == nil {
			pv.vidFrame.Lock()
			hold := (pv.vidFrame.paused || pv.vidFrame.sliderActive) && isFirstFrameRead
			index := pv.vidFrame.index
			pv.vidFrame.Unlock()
			if hold || index < 0 {
				time.Sleep(poll)
				continue
			}

			// The frame that should be on screen now.
			target := int(pv.clock.now() / frameTime)
			if isFirstFrameRead && index > target {
				pv.vidFrame.Lock()
				pv.vidFrame.buffering = false
				pv.vidFrame.Unlock()
				time.Sleep(poll)
				continue
			}

			pv.vidFrame.Lock()
			pv.vidFrame.buffering = index < target-1 && totalFrames-index > 0
			pv.vidFrame.Unlock()

			// Frames that are already late are read but not shown.
			dst := scratch
			late := isFirstFrameRead && index < target
			if _, err := io.ReadFull(vidRBuffered, dst); err != nil {
				pv.vidFrame.Lock()
				if err == io.EOF || err == io.ErrUnexpectedEOF {
					pv.vidFrame.index = -1
				} else if ctx.Err() == nil {
					pv.vidFrame.err = err
				}
				pv.vidFrame.Unlock()
				return
			}
			pv.vidFrame.Lock()
			if !late {
				copy(pv.vidFrame.buf, dst)
			}
			if pv.vidFrame.index >= 0 {
				pv.vidFrame.index++
			}
			isFirstFrameRead = true
			pv.vidFrame.Unlock()
		}
	}()
}

// soundTitle is the label of sound i in the picker.
func (pv *BinkPreview) soundTitle(i int) string {
	if i < 0 || i >= len(pv.sounds) {
		return "No sound"
	}
	return pv.sounds[i].Title
}

func (pv *BinkPreview) drawSearchAll() {
	pv.search.Lock()
	running, all, status, searched := pv.search.running, pv.search.all, pv.search.status, pv.search.searched
	pv.search.Unlock()
	// SameLine only before something is drawn: a trailing SameLine would
	// leave the cursor at the end of the sound row and squeeze the video
	// into the space right of it.
	switch {
	case running:
		imgui.SameLine()
		imgui.TextUnformatted(status)
	case pv.FindSounds != nil && searched && !all:
		imgui.SameLine()
		if imgui.SmallButton("Search all sound banks") {
			pv.startSoundSearch(true)
		}
		imgui.SetItemTooltip(`Also list Wwise sounds of the video's length from every sound bank, not only the cutscene and logo banks.
Reading every bank takes a while the first time. Many sounds share common lengths, so check what you hear.`)
	}
}

func (pv *BinkPreview) drawSoundBar() {
	pv.takeSearchResults()
	if len(pv.sounds) == 0 {
		imutils.Textf("%v No sound found for this video", fnt.I.VolumeOff)
		imgui.SetItemTooltip(`This video file has no audio track, and no Wwise sound of the same length was found in the cutscene and logo banks.
Newer game builds keep video sound in Wwise, not in the video. Some videos (e.g. stratagem previews) play without sound in the game.`)
		pv.drawSearchAll()
		return
	}
	imgui.AlignTextToFramePadding()
	imgui.TextUnformatted("Sound")
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(260))
	if imgui.BeginCombo("##sound", pv.soundTitle(pv.soundIdx)) {
		if imgui.SelectableBoolV(pv.soundTitle(-1), pv.soundIdx == -1, 0, imgui.NewVec2(0, 0)) {
			pv.selectSound(-1)
		}
		for i, s := range pv.sounds {
			imgui.PushIDInt(int32(i))
			if imgui.SelectableBoolV(s.Title, pv.soundIdx == i, 0, imgui.NewVec2(0, 0)) && pv.soundIdx != i {
				pv.selectSound(i)
			}
			if s.Note != "" {
				imutils.SetItemTooltip(s.Note)
			}
			imgui.PopID()
		}
		imgui.EndCombo()
	}
	if pv.soundIdx >= 0 && pv.sounds[pv.soundIdx].Note != "" {
		imutils.SetItemTooltip(pv.sounds[pv.soundIdx].Note)
	}

	imgui.SameLine()
	icon := fnt.I.VolumeUp
	if pv.muted || pv.volume == 0 {
		icon = fnt.I.VolumeOff
	}
	if imgui.Button(icon) || imgui.Shortcut(imgui.KeyChord(imgui.KeyM)) {
		pv.muted = !pv.muted
		pv.updateVolume()
	}
	imgui.SetItemTooltip("Mute / unmute (M)")
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(100))
	if imgui.SliderFloatV("##volume", &pv.volume, 0, 100, "%.0f%%", imgui.SliderFlagsNoInput) {
		pv.muted = false
		pv.updateVolume()
	}

	pv.drawSearchAll()

	if a := pv.audio; a != nil {
		switch {
		case !a.loaded.Load():
			imgui.SameLine()
			imgui.TextUnformatted("Loading sound...")
		case a.err != nil:
			imgui.SameLine()
			imutils.TextError(a.err)
		case len(a.notes) > 0:
			imgui.SameLine()
			imgui.TextUnformatted(fnt.I.Info)
			if imgui.BeginItemTooltip() {
				imgui.TextUnformatted("The sound has some inaccuracies in preview mode:")
				for _, n := range a.notes {
					imutils.BulletText(n)
				}
				imgui.EndTooltip()
			}
		}
	}
}

func (pv *BinkPreview) Draw() {
	imgui.PushIDInt(int32(pv.textureID))
	defer imgui.PopID()

	pv.startAudioIfReady()
	pv.drawSoundBar()

	barHeight := imgui.FrameHeightWithSpacing()
	barPos := imgui.CursorPos()
	barPos.Y += imgui.ContentRegionAvail().Y - barHeight
	barPos.Y += imgui.CurrentStyle().ItemSpacing().Y

	size := imgui.ContentRegionAvail()
	size.Y -= barHeight
	// fork (FORK.md 100): libbink2 has no in-loop filters for these revisions; one line under
	// the picture says so
	filterNote := pv.pictures && pv.header.Version == 2 && (pv.header.Revision == 'l' || pv.header.Revision == 'n')
	if filterNote {
		size.Y -= imgui.TextLineHeightWithSpacing()
	}

	vidSize := size
	vidAR := float32(pv.vidWidth) / float32(max(pv.vidHeight, 1))
	if vidSize.X/vidSize.Y < vidAR {
		vidSize.Y = vidSize.X / vidAR
	}
	if vidSize.X/vidSize.Y > vidAR {
		vidSize.X = vidSize.Y * vidAR
	}

	restartVideoStreamAtFrame := -1

	// Without pictures the clock alone moves the video on.
	if !pv.pictures {
		pv.vidFrame.Lock()
		if pv.vidFrame.index >= 0 && !pv.vidFrame.sliderActive {
			pv.vidFrame.index = int(pv.clock.now() / pv.vidFrameTime)
			if pv.vidFrame.index >= pv.vidTotalFrames {
				pv.vidFrame.index = -1
			}
		}
		pv.vidFrame.Unlock()
	}

	pv.vidFrame.Lock()
	ended := pv.vidFrame.index == -1
	pv.vidFrame.Unlock()
	if ended {
		pv.setPaused(true)
		restartVideoStreamAtFrame = 0
	}

	imgui.SetNextWindowPosV(
		imgui.CursorScreenPos().Add(size.Div(2)),
		imgui.CondAlways,
		imgui.NewVec2(0.5, 0.5),
	)
	imgui.SetNextWindowSize(vidSize)
	togglePause := false
	if imgui.BeginChildStr("##video") {
		pv.vidFrame.Lock()
		switch {
		case pv.vidFrame.err != nil:
			imutils.TextError(pv.vidFrame.err)
		case !pv.pictures:
			dl := imgui.WindowDrawList()
			p0 := imgui.CursorScreenPos()
			dl.AddRectFilled(p0, p0.Add(vidSize), imgui.ColorU32Vec4(imgui.NewVec4(0.05, 0.05, 0.06, 1)))
			imgui.InvisibleButton("##picture", vidSize)
			if imgui.IsItemClicked() {
				togglePause = true
			}
			imgui.SetCursorScreenPos(p0.Add(imutils.SVec2(12, 12)))
			imgui.PushTextWrapPosV(imgui.CursorPosX() + vidSize.X - imutils.S(24))
			h := pv.header
			imutils.Textf("%v Bink 2 video (%c revision), %vx%v, %v frames at %.2f fps, %v",
				fnt.I.Info, h.Revision, h.Width, h.Height, h.Frames,
				float64(h.FPSNum)/float64(h.FPSDen), formatPlayerTimeF(float32(h.Duration().Seconds()), false))
			imgui.TextUnformatted("FFmpeg can't decode Bink 2 pictures, so only the timeline and the sound play here. Export as .bk2 to watch the video in RAD Video Tools.")
			imgui.PopTextWrapPos()
		default:
			imgui.Image(pv.textureRef, vidSize)
			if pv.vidFrame.index != pv.displayedFrameIndex && len(pv.vidFrame.buf) > 0 {
				gl.BindTexture(gl.TEXTURE_2D, pv.textureID)
				gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA, int32(pv.vidWidth), int32(pv.vidHeight), 0, gl.RGBA, gl.UNSIGNED_BYTE, unsafe.Pointer(&pv.vidFrame.buf[0]))
				gl.BindTexture(gl.TEXTURE_2D, 0)
				pv.displayedFrameIndex = pv.vidFrame.index
			}
			if imgui.IsItemClicked() {
				togglePause = true
			}
		}
		pv.vidFrame.Unlock()
	}
	imgui.EndChild()
	if filterNote {
		imgui.SetCursorPosY(barPos.Y - imgui.TextLineHeightWithSpacing() - imgui.CurrentStyle().ItemSpacing().Y)
		imutils.TextDisabled(fmt.Sprintf("%v KB2%c video: decoded without its filters, so dark blocks can build up between keyframes", fnt.I.Info, pv.header.Revision))
		imgui.SetItemTooltip("Bink 2 pictures come from libbink2, which has no in-loop filters for this revision.\nExport as .bk2 and play it in RAD Video Tools for the exact video.")
	}

	imgui.SetCursorPos(barPos)

	pv.vidFrame.Lock()
	isBuffering := pv.vidFrame.buffering && pv.pictures
	paused := pv.vidFrame.paused
	index := pv.vidFrame.index
	pv.vidFrame.Unlock()

	playPauseIcon := fnt.I.Pause
	if paused {
		playPauseIcon = fnt.I.PlayArrow
	}
	if imgui.Button(playPauseIcon) || imgui.Shortcut(imgui.KeyChord(imgui.KeySpace)) {
		togglePause = true
	}
	if togglePause {
		pv.setPaused(!paused)
	}
	shortcutSeekDelta := int(time.Second * 10 / pv.vidFrameTime)
	if imgui.Shortcut(imgui.KeyChord(imgui.KeyLeftArrow)) {
		restartVideoStreamAtFrame = index - shortcutSeekDelta
	}
	if imgui.Shortcut(imgui.KeyChord(imgui.KeyRightArrow)) {
		restartVideoStreamAtFrame = index + shortcutSeekDelta
	}
	imgui.SetItemTooltip(fnt.I.PlayPause + ` Left-click or space to play/pause
` + fnt.I.ArrowsOutward + ` Left/right arrow keys to seek 10s back/forward
M to mute`)

	imgui.SameLine()
	if pv.sliderFrameIdx == -1 {
		pv.sliderFrameIdx = 0
	}
	imutils.Textf(
		"%v / %v",
		formatPlayerTimeF(float32(pv.vidFrameTime.Seconds()*float64(pv.sliderFrameIdx)), true),
		formatPlayerTimeF(float32(pv.vidFrameTime.Seconds()*float64(pv.vidTotalFrames)), true),
	)
	imgui.SameLine()
	imgui.SetNextItemWidth(-math.SmallestNonzeroFloat32)
	if isBuffering {
		imgui.ProgressBar(float32(-1 * imgui.Time()))
	} else {
		imgui.SliderIntV("##time", &pv.sliderFrameIdx, 0, int32(pv.vidTotalFrames), "", imgui.SliderFlagsAlwaysClamp)
	}

	pv.vidFrame.Lock()
	pv.vidFrame.sliderActive = imgui.IsItemActive()
	if imgui.IsItemDeactivatedAfterEdit() {
		restartVideoStreamAtFrame = int(pv.sliderFrameIdx)
	} else if !imgui.IsItemActive() {
		pv.sliderFrameIdx = int32(max(pv.vidFrame.index-1, 0))
	}
	pv.vidFrame.Unlock()

	if restartVideoStreamAtFrame != -1 {
		restartVideoStreamAtFrame = min(max(restartVideoStreamAtFrame, 0), pv.vidTotalFrames-1)
		if err := pv.reloadVideoStream(restartVideoStreamAtFrame); err != nil {
			pv.vidFrame.Lock()
			pv.vidFrame.err = err
			pv.vidFrame.Unlock()
		}
	}
}
