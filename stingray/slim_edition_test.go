// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package stingray

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/pierrec/lz4/v4"
)

func le(t *testing.T, vs ...any) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, v := range vs {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

// makeDSAR packs chunks into a DSAR file.
func makeDSAR(t *testing.T, chunks [][]byte) []byte {
	t.Helper()
	hdr := DSARHeader{Magic: [4]byte{'D', 'S', 'A', 'R'}, ChunkCount: uint32(len(chunks))}
	infos := make([]DSARChunk, len(chunks))
	at := uint64(binary.Size(hdr) + len(chunks)*binary.Size(DSARChunk{}))
	hdr.HeaderAndChunkInfoSize = uint32(at)
	var body []byte
	for i, c := range chunks {
		stored, how := c, DSARCompressionUncompressed
		buf := make([]byte, lz4.CompressBlockBound(len(c)))
		if n, err := lz4.CompressBlock(c, buf, nil); err != nil {
			t.Fatal(err)
		} else if n > 0 && n < len(c) {
			stored, how = buf[:n], DSARCompressionLZ4
		}
		infos[i] = DSARChunk{
			UncompressedOffset: hdr.UncompressedDataSize,
			CompressedOffset:   at,
			UncompressedSize:   uint32(len(c)),
			CompressedSize:     uint32(len(stored)),
			Compression:        how,
		}
		hdr.UncompressedDataSize += uint64(len(c))
		at += uint64(len(stored))
		body = append(body, stored...)
	}
	return append(le(t, hdr, infos), body...)
}

// makeArchive is an archive with n files and some main data after its tables.
func makeArchive(t *testing.T, id, n int) (*Archive, []byte) {
	ar := &Archive{ID: Hash{Value: uint64(id)}}
	for i := range n {
		// Some files are in more than one archive.
		ar.AddFile(NewFileID(Hash{Value: uint64(1000 + (id*7+i)%900)}, Hash{Value: uint64(5 + i%3)}), uint32(id*100+i+1), 16)
	}
	b, err := ar.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return ar, append(b, bytes.Repeat([]byte{byte(id)}, 3000)...)
}

func makeSlimDir(t *testing.T) (fsys fstest.MapFS, archives []*Archive) {
	rng := rand.New(rand.NewPCG(1, 2))
	fsys = fstest.MapFS{}
	const nBundles = 3
	var chunks [nBundles][][]byte
	var sizes [nBundles]uint32
	var items []DSAAArchiveItem
	for id := 1; id <= 60; id++ {
		// From an empty table to one of several chunks.
		ar, data := makeArchive(t, id, []int{0, 1, 5, 40, 90}[id%5])
		archives = append(archives, ar)
		item := DSAAArchiveItem{Header: DSAAArchiveItemHeader{Size: uint64(len(data))}, Filename: fmt.Sprintf("%016x", id)}
		for off := 0; off < len(data); {
			// An entry is a run of chunks in one bundle.
			b := rng.IntN(nBundles)
			item.Entries = append(item.Entries, DSAAEntry{ArchiveOffset: uint32(off), UncompressedBundleOffset: sizes[b], BundleIndex: uint8(b)})
			for range 1 + rng.IntN(3) {
				n := min(40+rng.IntN(2000), len(data)-off)
				if n == 0 {
					break
				}
				chunks[b] = append(chunks[b], data[off:off+n])
				sizes[b] += uint32(n)
				off += n
			}
		}
		items = append(items, item)
		if id%4 == 0 {
			items = append(items, DSAAArchiveItem{Filename: item.Filename + ".stream"})
		}
	}
	names := make([]string, nBundles)
	for b := range names {
		names[b] = fmt.Sprintf("bundles.%02d.nxa", b)
		fsys[names[b]] = &fstest.MapFile{Data: makeDSAR(t, chunks[b])}
	}

	hdr := DSAAHeader{Magic: [4]byte{'D', 'S', 'A', 'A'}, NxaFilenameOffsetCount: nBundles, ArchiveItemCount: uint32(len(items))}
	base := binary.Size(hdr) + len(items)*binary.Size(DSAAArchiveItemHeader{}) + nBundles*4
	var tail []byte
	put := func(b []byte) uint32 {
		at := base + len(tail)
		tail = append(tail, b...)
		return uint32(at)
	}
	var itemHeaders []DSAAArchiveItemHeader
	for _, it := range items {
		it.Header.FilenameOffset = put([]byte(it.Filename + "\x00"))
		it.Header.EntriesCount = uint32(len(it.Entries))
		it.Header.EntriesOffset = uint64(put(le(t, it.Entries)))
		itemHeaders = append(itemHeaders, it.Header)
	}
	var nameOffsets []uint32
	for _, n := range names {
		nameOffsets = append(nameOffsets, put([]byte(n+"\x00")))
	}
	dsaa := append(le(t, hdr, itemHeaders, nameOffsets), tail...)
	fsys["bundles.nxa"] = &fstest.MapFile{Data: makeDSAR(t, [][]byte{dsaa[:100], dsaa[100:]})}

	for id := 101; id <= 110; id++ {
		ar, data := makeArchive(t, id, 8)
		archives = append(archives, ar)
		name := fmt.Sprintf("%016x", id)
		fsys[name] = &fstest.MapFile{Data: makeDSAR(t, [][]byte{data[:2000], data[2000:]})}
		if id%2 == 0 {
			fsys[name+".stream"] = &fstest.MapFile{Data: makeDSAR(t, [][]byte{{1, 2, 3}})}
		}
	}
	return fsys, archives
}

func checkDataDir(t *testing.T, dd *DataDir, archives []*Archive) {
	t.Helper()
	files, inArchive := map[FileID][]FileInfo{}, map[Hash][]FileID{}
	for _, ar := range archives {
		for _, f := range ar.Files {
			info := FileInfo{ArchiveID: ar.ID}
			for typ := range NumDataType {
				info.Files[typ] = Locus{Offset: f.Offsets[typ], Size: f.Sizes[typ]}
			}
			files[f.ID] = append(files[f.ID], info)
			inArchive[ar.ID] = append(inArchive[ar.ID], f.ID)
		}
	}
	if !reflect.DeepEqual(dd.Files, files) {
		t.Error("files differ (or their archives are in another order)")
	}
	if !reflect.DeepEqual(dd.Archives, inArchive) {
		t.Error("archives differ")
	}
}

func TestOpenDataDirSlim(t *testing.T) {
	fsys, archives := makeSlimDir(t)
	last := -1
	dd, err := OpenDataDirFS(t.Context(), fsys, "slim", func(curr, total int) {
		if curr != last+1 || curr >= total {
			t.Errorf("progress %v of %v after %v", curr, total, last)
		}
		last = curr
	})
	if err != nil {
		t.Fatal(err)
	}
	if !dd.IsSlimEdition || len(dd.SingleArchiveBundles) != 10 || len(dd.Bundles) != 3 {
		t.Errorf("slim %v, %v single archives, %v bundles", dd.IsSlimEdition, len(dd.SingleArchiveBundles), len(dd.Bundles))
	}
	checkDataDir(t, dd, archives)
	delete(fsys, "bundles.01.nxa")
	if _, err := OpenDataDirFS(t.Context(), fsys, "slim", nil); err == nil || !strings.Contains(err.Error(), "bundles.01.nxa") {
		t.Errorf("missing bundle: %v", err)
	}
}

func TestOpenDataDirFat(t *testing.T) {
	fsys := fstest.MapFS{"readme.txt": {Data: []byte("x")}}
	var archives []*Archive
	for id := 1; id <= 50; id++ {
		ar, data := makeArchive(t, id, id)
		if id == 50 {
			ar.ID = Hash{Value: 0x9ba626afa44a3aa3}
		}
		archives = append(archives, ar)
		fsys[fmt.Sprintf("%016x", ar.ID.Value)] = &fstest.MapFile{Data: data}
	}
	dd, err := OpenDataDirFS(t.Context(), fsys, "fat", nil)
	if err != nil {
		t.Fatal(err)
	}
	checkDataDir(t, dd, archives)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := OpenDataDirFS(ctx, fsys, "fat", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	fsys["0000000000000003"] = &fstest.MapFile{Data: []byte("not an archive")}
	if _, err := OpenDataDirFS(t.Context(), fsys, "fat", nil); err == nil {
		t.Error("broken archive opened")
	}
}

func TestInOrder(t *testing.T) {
	for _, n := range []int{0, 1, 3, 200} {
		var running atomic.Int32
		var got []int
		err := inOrder(t.Context(), n, 4, func(i int) (int, error) {
			if r := running.Add(1); r > 4 {
				t.Errorf("%v at a time", r)
			}
			defer running.Add(-1)
			return i * i, nil
		}, func(i, v int) error {
			if v != i*i {
				t.Errorf("%v: %v", i, v)
			}
			got = append(got, i)
			return nil
		})
		if err != nil || len(got) != n {
			t.Errorf("%v of %v, %v", len(got), n, err)
		}
	}
	boom := errors.New("boom")
	var used int
	err := inOrder(t.Context(), 100, 4, func(i int) (int, error) {
		if i >= 20 {
			return 0, fmt.Errorf("%v: %w", i, boom)
		}
		return i, nil
	}, func(int, int) error { used++; return nil })
	if !errors.Is(err, boom) || !strings.HasPrefix(err.Error(), "20:") || used != 20 {
		t.Errorf("used %v, %v", used, err)
	}
	if err := inOrder(t.Context(), 100, 4, func(i int) (int, error) { return i, nil }, func(i, _ int) error {
		if i == 5 {
			return boom
		}
		return nil
	}); err != boom {
		t.Errorf("use: %v", err)
	}
}
