package extractor_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
)

func newSaveCtx(runner *exec.Runner, out string) *extractor.Context {
	c, _ := extractor.NewContext(context.Background(), stingray.NewFileID(stingray.Hash{}, stingray.Hash{}),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, runner, appconfig.Config{}, out, nil,
		func(string, ...any) {}, func(string, ...any) {})
	return c
}

// A document past 4 GiB gets a second buffer; the glb must come with its .bin.
func TestSaveGlbWritesExtraBuffers(t *testing.T) {
	dir := t.TempDir()
	doc := gltf.NewDocument()
	doc.Buffers = []*gltf.Buffer{{ByteLength: 4, Data: []byte{1, 2, 3, 4}}, {ByteLength: 4, Data: []byte{5, 6, 7, 8}}}
	if err := extractor.SaveDocument(newSaveCtx(exec.NewRunner(), filepath.Join(dir, "x")), doc, "unit", "glb"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x.unit.glb", "x.unit.1.bin"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%v not written: %v", name, err)
		}
	}
	loaded, err := gltf.Open(filepath.Join(dir, "x.unit.glb"))
	if err != nil {
		t.Fatalf("written glb does not load: %v", err)
	}
	if len(loaded.Buffers) != 2 || string(loaded.Buffers[1].Data) != string([]byte{5, 6, 7, 8}) {
		t.Errorf("second buffer did not round-trip")
	}
}

func TestSaveUnknownFormatFails(t *testing.T) {
	doc := gltf.NewDocument()
	if err := extractor.SaveDocument(newSaveCtx(exec.NewRunner(), filepath.Join(t.TempDir(), "x")), doc, "unit", "fbx"); err == nil {
		t.Error("unknown format reported success")
	}
}

func blendRunner(t *testing.T, prog string) *exec.Runner {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX true/false")
	}
	r := exec.NewRunner()
	if !r.AddWithName("hd2_accurate_blender_importer", prog) {
		t.Skipf("%v not found", prog)
	}
	return r
}

// The importer dying early used to leave the export blocked forever.
func TestSaveBlendImporterDiesEarly(t *testing.T) {
	r := blendRunner(t, "false")
	doc := gltf.NewDocument()
	doc.Buffers = []*gltf.Buffer{{ByteLength: 8 << 20, Data: make([]byte, 8<<20)}}
	done := make(chan error, 1)
	go func() {
		done <- extractor.SaveDocument(newSaveCtx(r, filepath.Join(t.TempDir(), "y")), doc, "unit", "blend")
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("dead importer reported success")
		}
	case <-time.After(20 * time.Second):
		t.Fatal(".blend export blocked with a dead importer")
	}
}

// An importer that exits cleanly but writes nothing is not a success.
func TestSaveBlendNoFileIsError(t *testing.T) {
	r := blendRunner(t, "true")
	doc := gltf.NewDocument()
	if err := extractor.SaveDocument(newSaveCtx(r, filepath.Join(t.TempDir(), "z")), doc, "unit", "blend"); err == nil {
		t.Error("no .blend written but reported success")
	}
}

// An .stl is one closed print of the size asked for (FORK.md 286).
func TestSaveStl(t *testing.T) {
	doc := gltf.NewDocument()
	doc.Meshes = []*gltf.Mesh{{Primitives: []*gltf.Primitive{{
		Attributes: gltf.Attribute{gltf.POSITION: modeler.WritePosition(doc, [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}, {0, 0, 1}})},
		Indices:    gltf.Index(modeler.WriteIndices(doc, []uint16{0, 2, 1, 0, 1, 3, 0, 3, 2, 1, 2, 3})),
	}}}}
	doc.Nodes = []*gltf.Node{{Mesh: gltf.Index(0)}}
	doc.Scenes[0].Nodes = []uint32{0}
	name := filepath.Join(t.TempDir(), "x")
	if err := extractor.SaveDocument(newSaveCtx(exec.NewRunner(), name), doc, "unit", "stl"); err != nil {
		t.Fatal(err)
	}
	if s, err := os.Stat(name + ".unit.stl"); err != nil || (s.Size()-84)%50 != 0 || s.Size() < 100_000 {
		t.Errorf("%v %v", s, err)
	}
}
