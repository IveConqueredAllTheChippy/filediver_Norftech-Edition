// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Visibility masks (and mounts, units) of the build a preview reads from when that is not
// the browsed build: the versions slider, cut content, the diff grid and the Kit
// Assembler's "Parts from build". Without this, units of an older build were drawn with
// the browsed build's masks, so cut vehicles whose masks only older builds have (colony
// rover, LAV/APC) showed every UV tile at once: whole and damaged panels on top of each
// other.

import (
	"errors"
	"sync"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/tablekey"
)

type dirEntityData struct {
	mu       sync.Mutex
	loaded   bool
	tl, ents []byte // plain tables, parsed on the GUI thread (datalib swaps globals)
	data     *datalib.BuildEntityData
	parsed   bool
}

type dirEntityCache struct {
	mu      sync.Mutex
	byDir   map[*stingray.DataDir]*dirEntityData
	changed chan struct{} // a load finished: previews should reload
}

// entityDataFor returns the entity data of dd's build, or nil while it is still being read
// (in the background; the preview reloads when it is there) or when there is none.
// Must be called on the GUI thread.
func (a *guiApp) entityDataFor(dd *stingray.DataDir) *datalib.BuildEntityData {
	if dd == nil || a.gameData == nil || dd == a.gameData.DataDir || dd.FS == nil {
		return nil
	}
	// the Kit Assembler already read this build's tables
	if src := a.kitAssembler.src; src != nil && src.dd == dd && src.parsed && src.data != nil {
		return src.data
	}
	c := &a.dirEntities
	c.mu.Lock()
	if c.byDir == nil {
		c.byDir = map[*stingray.DataDir]*dirEntityData{}
		c.changed = make(chan struct{}, 1)
	}
	e, ok := c.byDir[dd]
	if !ok {
		if len(c.byDir) >= 8 {
			clear(c.byDir)
		}
		e = &dirEntityData{}
		c.byDir[dd] = e
		changed := c.changed
		go func() {
			var tl, ents []byte
			var data *datalib.BuildEntityData
			keys, kerr := tablekey.FromEnvOptional()
			if kerr != nil {
				keys = nil
			}
			tl, ents, err := app.ReadEntityTables(dd.FS, keys)
			if errors.Is(err, tablekey.ErrSealed) {
				data, _ = app.EmbeddedEntityData(dd.FS)
			}
			if err != nil {
				tl, ents = nil, nil
			}
			e.mu.Lock()
			e.tl, e.ents, e.data, e.loaded = tl, ents, data, true
			e.mu.Unlock()
			select {
			case changed <- struct{}{}:
			default:
			}
		}()
	}
	c.mu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.loaded {
		return nil
	}
	if !e.parsed {
		e.parsed = true
		if e.tl != nil {
			e.data, _ = app.ExtractEntityTables(e.tl, e.ents)
			e.tl, e.ents = nil, nil
		}
	}
	return e.data
}

// entityDataArrived reloads the preview once another build's entity data has been read,
// so its units get their own visibility masks. Called every frame.
func (a *guiApp) entityDataArrived() {
	if a.dirEntities.changed == nil {
		return
	}
	select {
	case <-a.dirEntities.changed:
		if a.versions.previewDir.Load() != nil && a.preview != nil && a.preview.ActiveID().Type != previews.AssemblyTypeHash {
			a.reloadPreview()
		}
	default:
	}
}
