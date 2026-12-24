// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package stingray

// Reader for the bundles of the first Helldivers game (2015, Bitsquid engine,
// bundle version 0xF0000004).
//
// A bundle file is a 12 byte header (magic, unpacked size, zero) followed by
// chunks, each a 32-bit stored size and that many bytes. A chunk always unpacks
// to 64 KiB; one stored as exactly 64 KiB is not compressed, any other is zlib.
//
// The unpacked data is a file count, 256 bytes of engine data, one (type, name)
// pair per file, and then the files themselves: each one a header (type, name,
// number of variants, offset in the .stream file), its variant headers
// (properties, main size, stream size) and the variants' data. There is no table
// of offsets, so opening a bundle hops from file header to file header, unpacking
// only the chunks that hold one.

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"runtime"
	"sync"
)

const (
	hd1Magic          = 0xF0000004
	hd1ChunkSize      = 65536
	hd1BootBundle     = "9e13b2414b41b842" // resource_packages/boot
	hd1BundleHeadSize = 12
)

// HD1Bundle is where the chunks of one bundle file are.
type HD1Bundle struct {
	UnpackedSize uint64
	// Offset of each chunk's stored size in the bundle file, and
	// the end of the last chunk.
	Chunks []int64
}

// HD1Variant is one version of a file's contents. Files that differ by language
// or platform have more than one.
type HD1Variant struct {
	Properties uint32
	Files      [NumDataType]Locus
}

// HD1Part is a file Filediver makes up for a part of a Helldivers 1 file: one of the
// slots, other than the first, of a material file, or a variant other than the first.
type HD1Part struct {
	File       Hash // name of the file it is in
	Properties uint32
	Slot       ThinHash // if it is a material
	Index      int      // of the slot in the material file
}

// ConvertHD1 converts the main data of a Helldivers 1 file to the layout Helldivers 2
// uses for typ. It is set by package stingray/hd1.
var ConvertHD1 func(d *DataDir, id FileID, typ DataType, raw []byte) ([]byte, error)

var (
	hd1TypeMaterial = Sum("material")
	hd1TypeUnit     = Sum("unit")
)

func isHD1DataDir(fsys fs.FS) bool {
	f, err := fsys.Open(hd1BootBundle)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic uint32
	return binary.Read(f, binary.LittleEndian, &magic) == nil && magic == hd1Magic
}

func loadHD1Chunks(f seekableFile) (*HD1Bundle, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var hdr [3]uint32
	if err := binary.Read(f, binary.LittleEndian, &hdr); err != nil {
		return nil, err
	}
	if hdr[0] != hd1Magic {
		return nil, errors.New("invalid magic number")
	}
	res := &HD1Bundle{UnpackedSize: uint64(hdr[1])}
	numChunks := int((res.UnpackedSize + hd1ChunkSize - 1) / hd1ChunkSize)
	pos := int64(hd1BundleHeadSize)
	for range numChunks {
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return nil, err
		}
		var size uint32
		if err := binary.Read(f, binary.LittleEndian, &size); err != nil {
			return nil, fmt.Errorf("chunk %v of %v: %w", len(res.Chunks), numChunks, err)
		}
		res.Chunks = append(res.Chunks, pos)
		pos += 4 + int64(size)
		if size > hd1ChunkSize || pos > st.Size() {
			return nil, fmt.Errorf("chunk %v of %v: invalid size %v", len(res.Chunks)-1, numChunks, size)
		}
	}
	res.Chunks = append(res.Chunks, pos)
	return res, nil
}

// hd1Reader reads unpacked data of a bundle, keeping the last unpacked chunk.
type hd1Reader struct {
	f      seekableFile
	bundle *HD1Bundle
	idx    int
	stored []byte
	chunk  []byte
	zr     io.ReadCloser
}

func newHD1Reader(f seekableFile, bundle *HD1Bundle) *hd1Reader {
	return &hd1Reader{f: f, bundle: bundle, idx: -1, chunk: make([]byte, hd1ChunkSize)}
}

func (r *hd1Reader) loadChunk(idx int) error {
	if idx == r.idx {
		return nil
	}
	if idx < 0 || idx+1 >= len(r.bundle.Chunks) {
		return io.ErrUnexpectedEOF
	}
	r.idx = -1
	start, end := r.bundle.Chunks[idx]+4, r.bundle.Chunks[idx+1]
	if _, err := r.f.Seek(start, io.SeekStart); err != nil {
		return err
	}
	size := int(end - start)
	if size == hd1ChunkSize {
		if _, err := io.ReadFull(r.f, r.chunk); err != nil {
			return err
		}
		r.idx = idx
		return nil
	}
	if cap(r.stored) < size {
		r.stored = make([]byte, hd1ChunkSize)
	}
	r.stored = r.stored[:size]
	if _, err := io.ReadFull(r.f, r.stored); err != nil {
		return err
	}
	if r.zr == nil {
		zr, err := zlib.NewReader(bytes.NewReader(r.stored))
		if err != nil {
			return fmt.Errorf("chunk %v: %w", idx, err)
		}
		r.zr = zr
	} else if err := r.zr.(zlib.Resetter).Reset(bytes.NewReader(r.stored), nil); err != nil {
		return fmt.Errorf("chunk %v: %w", idx, err)
	}
	if _, err := io.ReadFull(r.zr, r.chunk); err != nil {
		return fmt.Errorf("chunk %v: %w", idx, err)
	}
	r.idx = idx
	return nil
}

func (r *hd1Reader) readAt(b []byte, off uint64) error {
	if off+uint64(len(b)) > r.bundle.UnpackedSize {
		return io.ErrUnexpectedEOF
	}
	for len(b) > 0 {
		if err := r.loadChunk(int(off / hd1ChunkSize)); err != nil {
			return err
		}
		n := copy(b, r.chunk[off%hd1ChunkSize:])
		b = b[n:]
		off += uint64(n)
	}
	return nil
}

type hd1File struct {
	id       FileID
	variants []HD1Variant
	slots    [][]ThinHash // of each variant, if it is a material
}

func loadHD1Bundle(fsys fs.FS, name string) (*HD1Bundle, []hd1File, error) {
	f, err := openSeekable(fsys, name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	bundle, err := loadHD1Chunks(f)
	if err != nil {
		return nil, nil, err
	}
	r := newHD1Reader(f, bundle)
	le := binary.LittleEndian

	var countBytes [4]byte
	if err := r.readAt(countBytes[:], 0); err != nil {
		return nil, nil, err
	}
	count := uint64(le.Uint32(countBytes[:]))
	pos := 4 + 256 + 16*count
	if pos > bundle.UnpackedSize {
		return nil, nil, fmt.Errorf("invalid file count %v", count)
	}

	files := make([]hd1File, 0, count)
	for i := range count {
		var h [24]byte
		if err := r.readAt(h[:], pos); err != nil {
			return nil, nil, fmt.Errorf("file %v of %v: %w", i, count, err)
		}
		pos += uint64(len(h))
		file := hd1File{id: FileID{Type: Hash{le.Uint64(h[0:])}, Name: Hash{le.Uint64(h[8:])}}}
		numVariants := uint64(le.Uint32(h[16:]))
		streamPos := uint64(le.Uint32(h[20:]))
		if pos+12*numVariants > bundle.UnpackedSize {
			return nil, nil, fmt.Errorf("file %v of %v: invalid variant count %v", i, count, numVariants)
		}
		vh := make([]byte, 12*numVariants)
		if err := r.readAt(vh, pos); err != nil {
			return nil, nil, fmt.Errorf("file %v of %v: %w", i, count, err)
		}
		pos += uint64(len(vh))
		for ; len(vh) > 0; vh = vh[12:] {
			v := HD1Variant{Properties: le.Uint32(vh)}
			v.Files[DataMain] = Locus{Offset: pos, Size: le.Uint32(vh[4:])}
			v.Files[DataStream] = Locus{Offset: streamPos, Size: le.Uint32(vh[8:])}
			pos += uint64(v.Files[DataMain].Size)
			streamPos += uint64(v.Files[DataStream].Size)
			file.variants = append(file.variants, v)
		}
		if file.id.Type == hd1TypeMaterial {
			for _, v := range file.variants {
				l := v.Files[DataMain]
				b := make([]byte, l.Size)
				if err := r.readAt(b, l.Offset); err != nil {
					return nil, nil, fmt.Errorf("file %v of %v: %w", i, count, err)
				}
				file.slots = append(file.slots, hd1MaterialSlots(b))
			}
		}
		files = append(files, file)
	}
	if pos > bundle.UnpackedSize {
		return nil, nil, fmt.Errorf("files end at %v, past the unpacked size %v", pos, bundle.UnpackedSize)
	}
	return bundle, files, nil
}

// hd1MaterialSlots returns the names of the slots in a material file.
func hd1MaterialSlots(b []byte) []ThinHash {
	le := binary.LittleEndian
	pos := 0
	u32 := func() uint64 {
		if pos > len(b)-4 {
			pos = len(b) + 1
			return 0
		}
		pos += 4
		return uint64(le.Uint32(b[pos-4:]))
	}
	skip := func(n uint64) {
		if pos > len(b) || n > uint64(len(b)-pos) {
			pos = len(b) + 1
			return
		}
		pos += int(n)
	}
	var slots []ThinHash
	u32() // version
	for range u32() {
		slot := ThinHash{uint32(u32())}
		skip(4 + 8)      // shader
		skip(12 * u32()) // textures
		skip(8 * u32())  // shader contexts
		skip(16 * u32()) // variables
		skip(u32())      // values
		if pos > len(b) {
			break
		}
		slots = append(slots, slot)
	}
	return slots
}

// HD1SubMaterial returns the name under which the material for
// a slot of a Helldivers 1 material file can be read.
func (d *DataDir) HD1SubMaterial(file Hash, slot ThinHash) Hash {
	if d == nil {
		return file
	}
	for i, s := range d.HD1MaterialSlots[file] {
		if s == slot {
			return HD1Part{File: file, Slot: slot, Index: i}.name()
		}
	}
	return file
}

// name returns the made up name of p. The first
// slot of a file's first variant has the file's name.
func (p HD1Part) name() Hash {
	if p.Properties == 0 && p.Index == 0 {
		return p.File
	}
	b := binary.LittleEndian.AppendUint64(nil, p.File.Value)
	if p.Index > 0 {
		b = binary.LittleEndian.AppendUint32(b, p.Slot.Value)
	}
	if p.Properties != 0 {
		b = binary.LittleEndian.AppendUint32(append(b, "variant"...), p.Properties)
	}
	return Sum(b)
}

func openDataDirHD1(ctx context.Context, fsys fs.FS, dirPath string, onProgress func(curr, total int)) (*DataDir, error) {
	ents, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var ids []Hash
	for _, ent := range ents {
		if !ent.Type().IsRegular() || path.Ext(ent.Name()) != "" || len(ent.Name()) != 16 {
			continue
		}
		id, err := ParseHash(ent.Name())
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}

	type result struct {
		bundle *HD1Bundle
		files  []hd1File
		err    error
	}
	results := make([]result, len(ids))
	next := make(chan int)
	done := make(chan struct{}, len(ids))
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for i := range next {
				r := &results[i]
				if r.err = ctx.Err(); r.err == nil {
					r.bundle, r.files, r.err = loadHD1Bundle(fsys, ids[i].StringEndian(binary.BigEndian))
				}
				done <- struct{}{}
			}
		})
	}
	go func() {
		for i := range ids {
			next <- i
		}
		close(next)
	}()
	for i := range ids {
		if onProgress != nil {
			onProgress(i, len(ids))
		}
		<-done
	}
	wg.Wait()

	dd := &DataDir{
		Path:       dirPath,
		FS:         fsys,
		Archives:   make(map[Hash][]FileID),
		Files:      make(map[FileID][]FileInfo),
		IsHD1:      true,
		HD1Bundles: make(map[Hash]*HD1Bundle),
		HD1Parts:   make(map[FileID]HD1Part),

		hd1MadeMu: new(sync.Mutex),

		HD1MaterialSlots: make(map[Hash][]ThinHash),
	}
	for i, r := range results {
		if r.err != nil {
			return nil, fmt.Errorf("bundle %v: %w", ids[i], r.err)
		}
		dd.HD1Bundles[ids[i]] = r.bundle
		for _, file := range r.files {
			if len(file.slots) > 0 {
				dd.HD1MaterialSlots[file.id.Name] = file.slots[0]
			}
			for vi, v := range file.variants {
				info := FileInfo{ArchiveID: ids[i], Files: v.Files}
				if file.id.Type == hd1TypeUnit {
					// The vertices are in the main data; converted units have them in GPU data.
					info.Files[DataGPU] = info.Files[DataMain]
				}
				part := HD1Part{File: file.id.Name, Properties: v.Properties}
				var slots []ThinHash
				if len(file.slots) > 0 {
					slots = file.slots[vi]
				}
				for idx := range max(1, len(slots)) {
					if idx > 0 {
						part.Slot, part.Index = slots[idx], idx
					}
					id := FileID{Type: file.id.Type, Name: part.name()}
					if id.Name != file.id.Name {
						dd.HD1Parts[id] = part
					}
					dd.Files[id] = append(dd.Files[id], info)
					dd.Archives[ids[i]] = append(dd.Archives[ids[i]], id)
				}
			}
		}
	}
	return dd, nil
}

// readConvertedHD1 returns the start of a file, converted to Helldivers 2's layout.
func readConvertedHD1(d *DataDir, id FileID, file FileInfo, typ DataType, nBytes int) ([]byte, error) {
	if ConvertHD1 == nil || typ == DataStream {
		return readNBytesHD1(d, file, typ, nBytes)
	}
	raw, err := readNBytesHD1(d, file, DataMain, int(file.Files[DataMain].Size))
	if err != nil {
		return nil, err
	}
	b, err := ConvertHD1(d, id, typ, raw)
	if err != nil {
		return nil, err
	}
	if nBytes < int(file.Files[typ].Size) {
		b = b[:min(nBytes, len(b))]
	}
	return b, nil
}

func readNBytesHD1(d *DataDir, file FileInfo, typ DataType, nBytes int) ([]byte, error) {
	if typ != DataMain {
		return readNBytesFat(d, file, typ, nBytes)
	}
	bundle, ok := d.HD1Bundles[file.ArchiveID]
	if !ok {
		return nil, fmt.Errorf("unknown bundle %v", file.ArchiveID)
	}
	f, err := openSeekable(d.FS, file.ArchiveID.StringEndian(binary.BigEndian))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, nBytes)
	if err := newHD1Reader(f, bundle).readAt(b, file.Files[typ].Offset); err != nil {
		return nil, err
	}
	return b, nil
}

// HD1Once returns what create made the first time it was called with this key.
// Package stingray/hd1 keeps what it has worked out about the whole game with it.
func (d *DataDir) HD1Once(key string, create func() any) any {
	if d.hd1MadeMu == nil {
		return create() // not a Helldivers 1 folder
	}
	d.hd1MadeMu.Lock()
	f, ok := d.hd1Made[key]
	if !ok {
		if d.hd1Made == nil {
			d.hd1Made = make(map[string]any)
		}
		f = sync.OnceValue(create)
		d.hd1Made[key] = f
	}
	d.hd1MadeMu.Unlock()
	return f.(func() any)()
}

// ReadHD1 reads the unpacked main data of one file variant in a bundle.
func (d *DataDir) ReadHD1(archive Hash, l Locus) ([]byte, error) {
	return readNBytesHD1(d, FileInfo{ArchiveID: archive, Files: [NumDataType]Locus{DataMain: l}}, DataMain, int(l.Size))
}
