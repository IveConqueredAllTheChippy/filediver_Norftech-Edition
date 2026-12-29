package stingray

// This file contains data structures and
// code specific to the "fat" (a.k.a. non-slim)
// version of the game.

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"path"
)

func openDataDirFat(ctx context.Context, fsys fs.FS, dirPath string, onProgress func(curr, total int)) (_ *DataDir, err error) {
	ents, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}

	dd := &DataDir{
		Path:     dirPath,
		FS:       fsys,
		Archives: make(map[Hash][]FileID),
		Files:    make(map[FileID][]FileInfo),
	}

	if err := inOrder(ctx, len(ents), tableReaders(), func(i int) (*Archive, error) {
		ent := ents[i]
		if !ent.Type().IsRegular() || path.Ext(ent.Name()) != "" {
			return nil, nil
		}
		f, err := fsys.Open(ent.Name())
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return LoadArchive(ent.Name(), f)
	}, func(i int, ar *Archive) error {
		if onProgress != nil {
			onProgress(i, len(ents))
		}
		if ar == nil {
			return nil
		}
		for _, fileData := range ar.Files {
			var file FileInfo
			file.ArchiveID = ar.ID
			for typ := range NumDataType {
				file.Files[typ] = Locus{
					Offset: fileData.Offsets[typ],
					Size:   fileData.Sizes[typ],
				}
			}
			dd.Files[fileData.ID] = append(dd.Files[fileData.ID], file)
			dd.Archives[ar.ID] = append(dd.Archives[ar.ID], fileData.ID)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return dd, nil
}

func readNBytesFat(d *DataDir, file FileInfo, typ DataType, nBytes int) ([]byte, error) {
	af, err := openSeekable(d.FS, fmt.Sprintf("%016x%v", file.ArchiveID.Value, typ.ArchiveFileExtension()))
	if err != nil {
		return nil, err
	}
	defer af.Close()
	if _, err := af.Seek(int64(file.Files[typ].Offset), io.SeekStart); err != nil {
		return nil, err
	}

	b := make([]byte, nBytes)
	if _, err := io.ReadFull(af, b); err != nil {
		return nil, err
	}
	return b, nil
}
