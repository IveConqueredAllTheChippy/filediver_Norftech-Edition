package bink

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/xypwn/filediver/bink"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
)

func extract(ctx *extractor.Context, save func(ctx *extractor.Context, r io.Reader) error) error {
	dataTypes := []stingray.DataType{stingray.DataMain}
	if ctx.Exists(ctx.FileID(), stingray.DataStream) {
		dataTypes = append(dataTypes, stingray.DataStream)
	} else {
		dataTypes = append(dataTypes, stingray.DataGPU)
	}

	var rs []io.Reader
	for _, dataType := range dataTypes {
		r, err := ctx.Open(ctx.FileID(), dataType)
		if err != nil {
			return err
		}
		rs = append(rs, r)
	}

	r := io.MultiReader(rs...)
	var hdr struct {
		Unk00 [16]byte
	}
	if err := binary.Read(r, binary.LittleEndian, &hdr); err != nil {
		return err
	}

	return save(ctx, r)
}

func ExtractBink(fileExt string) func(ctx *extractor.Context) error {
	return func(ctx *extractor.Context) error {
		return extract(ctx, func(ctx *extractor.Context, r io.Reader) error {
			out, err := ctx.CreateFile("." + fileExt)
			if err != nil {
				return err
			}
			defer out.Close()
			if _, err := io.Copy(out, r); err != nil {
				return err
			}
			return nil
		})
	}
}

func ConvertBinkToMP4(fileExt string) func(ctx *extractor.Context) error {
	return func(ctx *extractor.Context) error {
		if !ctx.Runner().Has("ffmpeg") {
			return ExtractBink(fileExt)(ctx)
		}

		return extract(ctx, func(ctx *extractor.Context, r io.Reader) error {
			data, err := io.ReadAll(r)
			if err != nil {
				return err
			}
			if h, err := bink.Parse(data); err == nil && h.Version == 2 {
				if bink.OpenBink2 == nil {
					// fork (FORK.md 100): FFmpeg can't read Bink 2 pictures; keep the .bk2
					return ExtractBink(fileExt)(ctx)
				}
				return bink2ToMP4(ctx, data, h)
			}
			r = bytes.NewReader(data)
			outPath, err := ctx.AllocateFile(".mp4")
			if err != nil {
				return err
			}
			return ctx.Runner().Run(
				"ffmpeg",
				nil,
				r,
				"-f", "bink",
				"-i", "pipe:",
				outPath,
			)
		})
	}
}

// bink2ToMP4 decodes the pictures of a Bink 2 video with the linked decoder and has FFmpeg
// encode them to .mp4 (FORK.md 100). The video's own Bink Audio 2 tracks are not in it.
func bink2ToMP4(ctx *extractor.Context, data []byte, h *bink.Header) error {
	dec, err := bink.OpenBink2(data)
	if err != nil {
		return fmt.Errorf("open Bink 2 decoder: %w", err)
	}
	defer dec.Close()
	w, hgt := dec.Size()
	frames, err := bink.NewFrameReader(dec, w, hgt, 0)
	if err != nil {
		return err
	}
	outPath, err := ctx.AllocateFile(".mp4")
	if err != nil {
		return err
	}
	return ctx.Runner().Run(
		"ffmpeg",
		nil,
		frames,
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%vx%v", w, hgt),
		"-framerate", fmt.Sprintf("%v/%v", h.FPSNum, h.FPSDen),
		"-i", "pipe:",
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2", // yuv420p needs an even size
		"-pix_fmt", "yuv420p",
		outPath,
	)
}
