package main

import (
	"encoding/json"
	"errors"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"io/fs"
	"os"
	"path/filepath"
)

type Preferences struct {
	GUIScale                       float32
	TargetFPS                      float64
	AutoCheckForUpdates            bool
	PreviewVideoVerticalResolution int
	AllowVideoMP4Export            bool
	ViewportLighting               string                // fork: viewport lighting preset name
	ViewportSeeThrough             bool                  // fork: see-through glass pass
	ViewportSeeThroughNoFX         bool                  // fork: see-through pass leaves effects solid
	ViewportGlassOpacity           float32               // fork: glass opacity, 0 = default 35%
	ViewportShieldsOff             bool                  // fork: energy shields hidden instead of glowing
	ViewportSky                    string                // fork: sky background name, "" = off
	ViewportSkyUnits               int                   // fork: sky spheres in levels: 0 sky mode, 1 as placed, 2 hidden (FORK.md 93)
	ViewportPost                   string                // fork: post-processing preset name, "" = off (FORK.md 92)
	ViewportPostCustom             previews.PostSettings // fork: the Custom post preset's settings
	BrowserView                    string                // fork: "folders" (or empty) or "list"
	TableKeyFile                   string                // fork: path of the user's own table key file (only the path, never the key)
	LastArchiveDir                 string                // fork: game version archive opened last, for the All builds window (FORK.md 202)
	BuildCacheMB                   int                   // fork: limit for the caches of archived builds, 0 = default, -1 = keep none (FORK.md 201)
	PatchNotesHTML                 bool                  // fork: Game Stats patch notes as HTML instead of Markdown
	PatchNotesDir                  string                // fork: folder the last patch notes were saved to
	HD1Source, HD2Source           gameSource            // fork: where each game was last opened from (FORK.md 125)
	Look                           imgui_wrapper.Look    // fork: interface skin and font (FORK.md 190)

	// TODO: Consider if it makes sense to have
	// this with the other preferences, since it
	// is kind of logically independent.
	ExportOutputDir      string
	ExportNotifyWhenDone bool
}

type _assert_comparable[T comparable] = struct{}

var _ = _assert_comparable[Preferences]{}

// Replaces p with preferences in JSON file specified by path.
// Leaves p unchanged if an error occurs. If the file isn't present,
// attempts to write the current state of p to the file.
func (p *Preferences) Load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return p.Save(path)
		}
		return err
	}
	newP := *p
	if err := json.Unmarshal(b, &newP); err != nil {
		return err
	}
	*p = newP
	return nil
}

func (p *Preferences) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path),
		os.ModePerm); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0666)
}
