package blend_helper

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	os_exec "os/exec"
	"time"

	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/exec"
)

type ScriptExitError struct {
	*os_exec.ExitError
	Stdout []byte
	Stderr []byte
}

// FullError returns a human-readable version with additional
// context. Contains line breaks (which regular Go error messages shouldn't).
func (e *ScriptExitError) FullError() string {
	return fmt.Sprintf("Blender exporter failed to execute: %v\n== Stdout Log==\n%s== Stderr Log ==\n%s", e.ExitError, e.Stdout, e.Stderr)
}

// exitCodeAccessViolation is the Windows status Blender sometimes exits
// with while shutting down after it has already saved the file.
const exitCodeAccessViolation = 0xC0000005

// ExportBlend runs the blender exporter script.
//
// May return a [ScriptExitError], which indicates that the script itself
// failed to execute, along with stdout and stderr for tracing.
func ExportBlend(doc *gltf.Document, outPath string, runner *exec.Runner) error {
	const blendExporter = "hd2_accurate_blender_importer"
	if !runner.Has(blendExporter) {
		return fmt.Errorf("cannot export as .blend: \"%v\" missing", blendExporter)
	}
	// A .blend left over from an earlier export must not count as this
	// export's result.
	if err := os.Remove(outPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	var stdout, stderr bytes.Buffer
	start := time.Now()
	cmd, err := runner.Start(blendExporter, &stdout, &stderr, read, "-", outPath)
	// The child has its own copy of the read end. Keeping ours open would
	// make the write below block forever if Blender exits before reading
	// everything (it would never see a broken pipe).
	read.Close()
	if err != nil {
		write.Close()
		return err
	}
	giveExtras(doc)
	encErr := gltf.NewEncoder(write).Encode(doc)
	write.Close()
	waitErr := cmd.Wait()

	var exitErr *os_exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if exitErr.ExitCode() != exitCodeAccessViolation || !savedSince(outPath, start) {
			return &ScriptExitError{
				ExitError: exitErr,
				Stdout:    stdout.Bytes(),
				Stderr:    stderr.Bytes(),
			}
		}
		// Crashed on the way out, but the file was saved first.
	} else if waitErr != nil {
		return waitErr
	}
	if encErr != nil {
		return fmt.Errorf("sending model to Blender: %w", encErr)
	}
	if !savedSince(outPath, start) {
		return fmt.Errorf("blender exporter finished but wrote no .blend file\n== Stdout Log==\n%s== Stderr Log ==\n%s", stdout.Bytes(), stderr.Bytes())
	}
	return nil
}

// giveExtras makes sure every material has extras (fork, FORK.md 157): the script looks for its
// settings there and gives up on a material without, like the baked ground of a level.
func giveExtras(doc *gltf.Document) {
	for _, m := range doc.Materials {
		if m.Extras == nil {
			m.Extras = map[string]any{"filediver_baked": 1}
		}
	}
}

// savedSince reports whether path is a non-empty file written at or after t.
func savedSince(path string, t time.Time) bool {
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		return false
	}
	return !info.ModTime().Before(t.Add(-2 * time.Second))
}
