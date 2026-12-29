package fileutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/mholt/archives"
	"github.com/xypwn/filediver/util"
)

func Download(ctx util.ProgressContext, dest, url string, perms int, progressStatus bool) (err error) {
	ctx.SetProgress(-1, "fetching")
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("get %v: %v", url, resp.Status)
	}

	f, err := os.OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_TRUNC, os.FileMode(perms))
	if err != nil {
		return err
	}
	// fork: closed before the removal (Windows cannot remove an open file), and err is the
	// function's result, so a failed or cancelled download leaves no partial file behind
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(dest)
		}
	}()

	ctx.SetProgress(0, "downloading")
	currentBytes := 0
	var buf [65536]byte
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		// fork: a read can return the last bytes together with io.EOF; they were dropped
		n, readErr := resp.Body.Read(buf[:])
		if _, err := f.Write(buf[:n]); err != nil {
			return err
		}
		currentBytes += n
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}

		if resp.ContentLength > 0 {
			statusSfx := ""
			if progressStatus {
				const mebi = 1 << 20
				statusSfx = fmt.Sprintf(" (%.1f/%.1f MiB)", float64(currentBytes)/mebi, float64(resp.ContentLength)/mebi)
			}
			ctx.SetProgress(float64(currentBytes)/float64(resp.ContentLength), "downloading"+statusSfx)
		}
	}
	return f.Sync()
}

func Unarchive(ctx util.ProgressContext, arPath string, dest string, stripFirstDir bool) (files []string, err error) {
	var arEx archives.Extractor
	{
		var ok bool
		arFormat, _, err := archives.Identify(ctx, arPath, nil)
		if err != nil {
			return nil, err
		}
		arEx, ok = arFormat.(archives.Extractor)
		if !ok {
			return nil, errors.New("unable to extract archive")
		}
	}

	// Limited exponential growth function, since we have to
	// guess the number of files in the archive.
	// 0 at x = 0, 1 at x = ∞, 0.5 at x = lambda.
	limitedExponential := func(x, lambda float64) float64 {
		return 1 - math.Pow(2, -x/lambda)
	}

	var extractedFileNames []string
	arR, err := os.Open(arPath)
	if err != nil {
		return nil, err
	}
	defer arR.Close()

	progCtx := ctx
	if err := arEx.Extract(ctx, arR, func(ctxCtx context.Context, fInfo archives.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if !fInfo.Mode().IsRegular() {
			return nil
		}
		f, err := fInfo.Open()
		if err != nil {
			return err
		}
		defer f.Close()
		nameInArchive := filepath.Clean(fInfo.NameInArchive)
		if stripFirstDir {
			i := strings.IndexAny(nameInArchive, "/\\")
			if i != -1 {
				nameInArchive = nameInArchive[i+1:]
			}
		}
		if !filepath.IsLocal(nameInArchive) {
			return nil // fork: would land outside dest (a plain prefix check let "../<dest>x" through)
		}
		path := filepath.Join(dest, nameInArchive)
		if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
			return err
		}
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fInfo.Mode())
		if err != nil {
			return err
		}
		defer out.Close()
		if _, err := io.Copy(out, f); err != nil {
			return err
		}
		extractedFileNames = append(extractedFileNames, nameInArchive)
		progCtx.SetProgress(limitedExponential(float64(len(extractedFileNames)), 5), "")
		return nil
	}); err != nil {
		return nil, err
	}
	return extractedFileNames, nil
}
