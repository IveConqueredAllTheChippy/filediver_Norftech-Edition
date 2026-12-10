//go:build gridharness

// Command configeditor draws the export options editor with "Show advanced options"
// ticked for a few frames (crash check, needs a display; Xvfb works).
package main

import (
	"fmt"
	"os"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/config"
)

func main() {
	var cfg appconfig.Config
	if os.Getenv("CFG_ZERO") == "" {
		config.InitDefault(&cfg)
	}
	w := float32(700)
	if os.Getenv("CFG_NARROW") != "" {
		w = 60
	}
	adv := true
	query := os.Getenv("CFG_QUERY")
	frame := 0
	err := imgui_wrapper.Main("config editor", imgui_wrapper.Options{
		WindowSize: imgui.NewVec2(800, 900),
		OnPreDraw: func(state *imgui_wrapper.State) error {
			state.FrameRate = 60 // Xvfb reports 0 Hz
			return nil
		},
		OnDraw: func(state *imgui_wrapper.State) {
			frame++
			imgui.SetNextWindowSize(imgui.NewVec2(w, 850))
			if imgui.Begin("Export options") {
				widgets.ConfigEditor(&cfg, &adv, &query)
			}
			imgui.End()
			if frame == 30 {
				fmt.Println("CONFIGEDITOR ok: 30 frames with advanced options shown")
				os.Exit(0)
			}
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
