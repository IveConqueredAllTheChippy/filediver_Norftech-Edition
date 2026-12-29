// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package patch writes Helldivers 2 patch archives, the files that asset mods are made of
// (FORK.md 183). It is the small part of Norftech HD2 Patch Exporter that Filediver needs;
// use that tool to copy files from one version of the game to another.
package patch

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/xypwn/filediver/stingray"
)

// Archive is the archive that is always loaded, which patches are named after.
var Archive = stingray.Hash{Value: 0x9ba626afa44a3aa3}

type File struct {
	ID    stingray.FileID
	Parts [stingray.NumDataType][]byte
}

const (
	headerSize = 72
	typeSize   = 32
	entrySize  = 80
	mainAlign  = 16
	gpuAlign   = 64
)

func alignUp(v, a int) int { return (v + a - 1) / a * a }

// Build lays the files out as the game does. Shader libraries and flow files need another
// alignment and are refused.
func Build(files []File) (parts [stingray.NumDataType][]byte, err error) {
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b File) int {
		return cmp.Or(cmp.Compare(a.ID.Type.Value, b.ID.Type.Value), cmp.Compare(a.ID.Name.Value, b.ID.Name.Value))
	})
	ar := stingray.Archive{}
	for i, f := range files {
		if i > 0 && f.ID == files[i-1].ID {
			return parts, fmt.Errorf("%v is in the patch twice", f.ID)
		}
		if t := f.ID.Type; t == stingray.Sum("shader_library") || t == stingray.Sum("flow") {
			return parts, fmt.Errorf("%v: files of this type can't be put into a patch", f.ID)
		}
		if n := len(ar.Types); n == 0 || ar.Types[n-1].Name != f.ID.Type {
			ar.Types = append(ar.Types, stingray.TypeData{Name: f.ID.Type, MainAlignment: mainAlign, GPUAlignment: gpuAlign})
		}
		ar.Types[len(ar.Types)-1].Count++
	}
	tableSize := headerSize + typeSize*len(ar.Types) + entrySize*len(files)
	var bufs [stingray.NumDataType]bytes.Buffer
	bufs[stingray.DataMain].Write(make([]byte, alignUp(tableSize, 256)))
	mainSum, gpuSum := 0, 0
	for i, f := range files {
		fd := stingray.FileData{
			ID: f.ID, MainBufferOffset: uint64(mainSum), GPUBufferOffset: uint64(gpuSum),
			MainAlignment: mainAlign, GPUAlignment: gpuAlign, Index: uint32(i),
		}
		for t := range f.Parts {
			align := gpuAlign
			if stingray.DataType(t) == stingray.DataMain {
				align = mainAlign
			}
			buf := &bufs[t]
			if len(f.Parts[t]) > 0 {
				buf.Write(make([]byte, alignUp(buf.Len(), align)-buf.Len()))
			}
			fd.Offsets[t], fd.Sizes[t] = uint64(buf.Len()), uint32(len(f.Parts[t]))
			buf.Write(f.Parts[t])
		}
		mainSum += alignUp(len(f.Parts[stingray.DataMain]), 256)
		gpuSum += alignUp(len(f.Parts[stingray.DataGPU]), 256)
		ar.Files = append(ar.Files, fd)
	}
	ar.Header.MagicNum = [4]byte{0x11, 0x00, 0x00, 0xf0}
	ar.Header.NumTypes, ar.Header.NumFiles = uint32(len(ar.Types)), uint32(len(ar.Files))
	ar.Header.ApproxMainSize, ar.Header.ApproxGPUSize = uint64(mainSum), uint64(gpuSum)
	var table bytes.Buffer
	for _, v := range []any{ar.Header, ar.Types, ar.Files} {
		if err := binary.Write(&table, binary.LittleEndian, v); err != nil {
			return parts, err
		}
	}
	if table.Len() != tableSize {
		return parts, fmt.Errorf("the table of contents has %v bytes instead of %v", table.Len(), tableSize)
	}
	for t := range bufs {
		parts[t] = bufs[t].Bytes()
	}
	copy(parts[stingray.DataMain], table.Bytes())
	if least := 256 * len(files); len(parts[stingray.DataMain]) < least { // as other tools do
		parts[stingray.DataMain] = append(parts[stingray.DataMain], make([]byte, least-len(parts[stingray.DataMain]))...)
	}
	return parts, nil
}

// Option is a part of a mod that the mod manager can turn on by itself.
type Option struct {
	Name, Description string
	Files             []File
}

type manifest struct {
	Version     int
	Guid        string
	Name        string
	Description string
	Options     []manifestOption
}

type manifestOption struct {
	Name        string
	Description string   `json:",omitempty"`
	Include     []string // folders in the zip
}

// WriteZip writes a mod that mod managers can install: manifest.json, a folder with the
// three files of a patch for every option, and a text that says what it is.
func WriteZip(w io.Writer, name, description string, options []Option, readme string) error {
	m := manifest{Version: 1, Name: name, Description: description}
	id := sha256.New()
	io.WriteString(id, name)
	z := zip.NewWriter(w)
	write := func(name string, b []byte) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		return err
	}
	built := make([][stingray.NumDataType][]byte, len(options))
	for i, o := range options {
		var err error
		if built[i], err = Build(o.Files); err != nil {
			return err
		}
		for _, part := range built[i] {
			id.Write(part)
		}
		m.Options = append(m.Options, manifestOption{o.Name, o.Description, []string{optionDir(i)}})
	}
	g := id.Sum(nil)[:16] // the same mod gets the same id
	g[6], g[8] = g[6]&0x0f|0x80, g[8]&0x3f|0x80
	m.Guid = fmt.Sprintf("%x-%x-%x-%x-%x", g[:4], g[4:6], g[6:8], g[8:10], g[10:])
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := write("manifest.json", b); err != nil {
		return err
	}
	for i, parts := range built {
		for t, part := range parts {
			if err := write(fmt.Sprintf("%v/%016x.patch_0%v", optionDir(i), Archive.Value, stingray.DataType(t).ArchiveFileExtension()), part); err != nil {
				return err
			}
		}
	}
	if err := write("README.txt", []byte(readme)); err != nil {
		return err
	}
	return z.Close()
}

func optionDir(i int) string { return fmt.Sprintf("Mods/Option%v", i+1) }
