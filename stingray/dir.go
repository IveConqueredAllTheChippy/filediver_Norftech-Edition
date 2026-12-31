package stingray

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"
)

// Locus represents the location
// of a single partial game file
// (i.e. just main, stream or GPU)
// within an archive.
type Locus struct {
	Offset uint64
	Size   uint32
}

// Exists returns whether the referenced
// partial game file has any contents.
func (l Locus) Exists() bool {
	return l.Size != 0
}

// FileInfo represent the component locations
// of a single game file.
type FileInfo struct {
	ArchiveID Hash
	Files     [NumDataType]Locus
}

func (f FileInfo) Exists(typ DataType) bool {
	return f.Files[typ].Exists()
}

// DataDir represents the collection of game files.
type DataDir struct {
	// Base directory path (for display; may be any label
	// when the data was opened with [OpenDataDirFS])
	Path string
	// File system holding the game data files
	FS fs.FS
	// Archive ID to files in that archive
	Archives map[Hash][]FileID
	// File ID to all file info (according to testing,
	// all file info structs in the slice should refer
	// to the same data).
	Files map[FileID][]FileInfo
	// Whether the edition of the
	// game is prod_slim.
	IsSlimEdition bool
	// === SLIM EDITION ONLY FIELDS === //
	DSAA                 *DSAA
	ArchiveDSAAIndices   map[Hash][NumDataType]int
	Bundles              []NXABundleInfo
	SingleArchiveBundles map[Hash][NumDataType]DSARStructure // single-archive DSAR bundles that are non-NXA, e.g. localized audio
	// === END                      === //

	layer   Layer // lies over the files, see WithLayer; nil in caches
	layerID Hash

	// === HELLDIVERS 1 ONLY FIELDS === //
	IsHD1      bool
	HD1Bundles map[Hash]*HD1Bundle
	// Files made up for parts of a game file; see HD1Part.
	HD1Parts map[FileID]HD1Part

	hd1MadeMu *sync.Mutex
	hd1Made   map[string]any // see HD1Once; a sync.Map would break the cache's struct hash
	// Names of the slots in each material file: one file holds the materials of all the slots of a unit.
	HD1MaterialSlots map[Hash][]ThinHash
	// === END                      === //
}

// Opens the "data" game directory, reading all file metadata. Ctx allows for rough cancellation (before each archive open).
// onProgress is optional.
func OpenDataDir(ctx context.Context, dirPath string, onProgress func(curr, total int)) (*DataDir, error) {
	return OpenDataDirFS(ctx, os.DirFS(dirPath), dirPath, onProgress)
}

// OpenDataDirFS is like [OpenDataDir], but reads the contents of the "data" game
// directory from fsys instead of the local disk. Files opened from fsys must
// implement [io.Seeker] (those of [os.DirFS] do). name is stored in [DataDir.Path].
func OpenDataDirFS(ctx context.Context, fsys fs.FS, name string, onProgress func(curr, total int)) (_ *DataDir, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("stingray: OpenDataDir: %w", err)
		}
	}()
	if isHD1DataDir(fsys) {
		return openDataDirHD1(ctx, fsys, name, onProgress)
	}
	if _, err := fs.Stat(fsys, "9ba626afa44a3aa3"); err == nil {
		// package/boot archive exists -> fat edition
		return openDataDirFat(ctx, fsys, name, onProgress)
	} else if errors.Is(err, fs.ErrNotExist) {
		// doesn't exist -> is contained in NXA bundle -> slim edition
		return openDataDirSlim(ctx, fsys, name, onProgress)
	} else {
		return nil, err
	}
}

// seekableFile is a file opened from [DataDir.FS].
type seekableFile interface {
	fs.File
	io.Seeker
}

// openSeekable opens name in fsys for reading and seeking.
func openSeekable(fsys fs.FS, name string) (seekableFile, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	sf, ok := f.(seekableFile)
	if !ok {
		f.Close()
		return nil, fmt.Errorf("opening %v: file system does not support seeking", name)
	}
	return sf, nil
}

// Attempts to read at most nBytes from the given file, or all bytes
// if nBytes is -1.
// Returns [ErrFileNotExist] if id doesn't exist and
// [ErrFileDataTypeNotExist] if the file exists, but
// doesn't have the requested data type.
func (d *DataDir) ReadAtMost(id FileID, typ DataType, nBytes int) ([]byte, error) {
	files := d.Files[id]
	if len(files) == 0 {
		return nil, ErrFileNotExist
	}
	file := files[0]
	if !file.Files[typ].Exists() {
		return nil, ErrFileDataTypeNotExist
	}

	if nBytes == -1 {
		nBytes = int(file.Files[typ].Size)
	} else {
		nBytes = min(int(file.Files[typ].Size), nBytes)
	}

	if d.layer != nil && file.ArchiveID == d.layerID {
		b, err := d.layer.ReadLayer(id, typ)
		if err != nil {
			return nil, err
		}
		return b[:min(len(b), nBytes)], nil
	}

	if d.IsHD1 {
		return readConvertedHD1(d, id, file, typ, nBytes)
	} else if d.IsSlimEdition {
		return readNBytesSlim(d, file, typ, nBytes)
	} else {
		return readNBytesFat(d, file, typ, nBytes)
	}
}

func (d *DataDir) Read(id FileID, typ DataType) ([]byte, error) {
	return d.ReadAtMost(id, typ, -1)
}

// ReadRaw is like [DataDir.Read], but returns the bytes as the game stores them,
// also for Helldivers 1, whose files Read converts to Helldivers 2's layout.
func (d *DataDir) ReadRaw(id FileID, typ DataType) ([]byte, error) {
	if !d.IsHD1 {
		return d.Read(id, typ)
	}
	files := d.Files[id]
	if len(files) == 0 {
		return nil, ErrFileNotExist
	}
	if !files[0].Files[typ].Exists() || typ == DataGPU {
		return nil, ErrFileDataTypeNotExist
	}
	return readNBytesHD1(d, files[0], typ, int(files[0].Files[typ].Size))
}

// RawRange is a range of bytes in one file of the data directory.
type RawRange struct {
	File        string // name of the file in the data directory
	Offset      int64
	Size        int64
	Compression DSARCompressionType // how the bytes are stored (always uncompressed outside prod_slim)
}

// RawRanges returns where the stored bytes of one part of a game file are:
// the range in the archive file for editions with loose archive files, or
// the compressed DSAR chunks for the prod_slim edition. Two game files whose
// raw ranges hold the same bytes have the same contents, so the ranges can
// be used to tell whether a file changed between game versions without
// reading it. Returns nil if the file has no such part.
func (d *DataDir) RawRanges(file FileInfo, typ DataType) ([]RawRange, error) {
	if !file.Files[typ].Exists() || (d.IsHD1 && typ == DataGPU) {
		return nil, nil
	}
	if d.layer != nil && file.ArchiveID == d.layerID {
		return nil, errors.New("the file is in a mod, not in the game")
	}
	if d.IsSlimEdition {
		return rawRangesSlim(d, file, typ)
	}
	if d.IsHD1 && typ == DataMain {
		// The chunks that hold the file; they may hold parts of others too.
		bundle := d.HD1Bundles[file.ArchiveID]
		first := file.Files[typ].Offset / hd1ChunkSize
		end := (file.Files[typ].Offset+uint64(file.Files[typ].Size)-1)/hd1ChunkSize + 1
		if bundle == nil || end >= uint64(len(bundle.Chunks)) {
			return nil, fmt.Errorf("invalid range in bundle %v", file.ArchiveID)
		}
		return []RawRange{{
			File:   fmt.Sprintf("%016x", file.ArchiveID.Value),
			Offset: bundle.Chunks[first],
			Size:   bundle.Chunks[end] - bundle.Chunks[first],
		}}, nil
	}
	return []RawRange{{
		File:   fmt.Sprintf("%016x%v", file.ArchiveID.Value, typ.ArchiveFileExtension()),
		Offset: int64(file.Files[typ].Offset),
		Size:   int64(file.Files[typ].Size),
	}}, nil
}
