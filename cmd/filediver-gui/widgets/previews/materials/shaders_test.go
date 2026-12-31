package materials

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jwalton/go-supportscolor"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/exec"
)

var runner *exec.Runner
var prt app.Printer

func init() {
	prt = app.NewConsolePrinter(
		supportscolor.Stderr().SupportsColor,
		os.Stderr,
		os.Stderr,
	)
	runner = exec.NewRunner()
	if ok := runner.Add("glslangValidator"); !ok {
		prt.Fatalf("glslangValidator not found. Download it from https://github.com/KhronosGroup/glslang/releases/latest and either place glslangValidator.exe in the cmd/filediver-gui/widgets/previews/materials folder or add it to your Path to run tests")
	}
}

type shader struct {
	source []byte
	lines  []glutils.LineEntry
	stage  string
}

var lineNumRegex = regexp.MustCompile(`0:(\d+)`)

func (s shader) validate() error {
	stdout := bytes.Buffer{}
	err := runner.Run("glslangValidator", &stdout, bytes.NewBuffer(s.source), "--stdin", "-S", s.stage)
	if err != nil {
		result := stdout.String()
		matches := lineNumRegex.FindAllStringSubmatchIndex(result, -1)
		parsedStdout := strings.Builder{}
		for i, match := range matches {
			if i == 0 {
				parsedStdout.WriteString(result[:match[0]])
			} else {
				parsedStdout.WriteString(result[matches[i-1][1]:match[0]])
			}
			lineNum, err := strconv.Atoi(result[match[2]:match[3]])
			if err != nil {
				return fmt.Errorf("parsing glslang output: %v", err)
			}
			index := lineNum - 1
			if index >= len(s.lines) {
				return fmt.Errorf("glslangValidator exceeded number of lines in shader source? %v >= %v", lineNum, len(s.lines))
			}
			parsedStdout.WriteString(fmt.Sprintf("%v:%v", s.lines[index].File, s.lines[index].Line))
			if i == len(matches)-1 {
				parsedStdout.WriteString(result[match[1]:])
			}
		}
		return fmt.Errorf("%v", parsedStdout.String())
	}
	return nil
}

func CreateProgramFromSources(fs fs.FS, paths ...string) ([]shader, error) {
	var shaders []shader
	for _, p := range paths {
		var shaderTypeName string
		ext := path.Ext(p)
		switch ext {
		case ".frag":
			shaderTypeName = "fragment"
		case ".vert":
			shaderTypeName = "vertex"
		case ".geom":
			shaderTypeName = "geometry"
		default:
			return nil, fmt.Errorf("\"%v\": unknown shader extension \"%v\"", p, ext)
		}

		data, lines, err := glutils.PreprocessSource(fs, p, true)
		if err != nil {
			return nil, fmt.Errorf("%v shader: %w", shaderTypeName, err)
		}

		shaders = append(shaders, shader{
			source: data,
			lines:  lines,
			stage:  ext[1:],
		})
	}
	return shaders, nil
}

func TestBuilding(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, buildingShaderSources...)
	if err != nil {
		t.Errorf("Failed to create building sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate building %v shader: %v", shader.stage, err)
		}
	}
}

func TestBugs(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, bugsShaderSources...)
	if err != nil {
		t.Errorf("Failed to create bugs sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate bugs %v shader: %v", shader.stage, err)
		}
	}
}

func TestSquidFlesh(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, squidFleshShaderSources...)
	if err != nil {
		t.Errorf("Failed to create squid flesh sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate squid flesh %v shader: %v", shader.stage, err)
		}
	}
}

func TestSquidMaster(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, squidMasterShaderSources...)
	if err != nil {
		t.Errorf("Failed to create squid master sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate squid master %v shader: %v", shader.stage, err)
		}
	}
}

func TestSquidObjective(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, squidObjectiveShaderSources...)
	if err != nil {
		t.Errorf("Failed to create squid objective sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate squid objective %v shader: %v", shader.stage, err)
		}
	}
}

func TestSquidRuin(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, squidRuinShaderSources...)
	if err != nil {
		t.Errorf("Failed to create squid ruin sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate squid ruin %v shader: %v", shader.stage, err)
		}
	}
}

func TestSquidRuinTriplanar(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, squidRuinTriplanarShaderSources...)
	if err != nil {
		t.Errorf("Failed to create triplanar squid ruin sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate triplanar squid ruin %v shader: %v", shader.stage, err)
		}
	}
}

func TestDebugObject(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, debugObjectShaderSources...)
	if err != nil {
		t.Errorf("Failed to create debug object sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate debug object %v shader: %v", shader.stage, err)
		}
	}
}

func TestEmissive(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, emissiveShaderSources...)
	if err != nil {
		t.Errorf("Failed to create emissive sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate emissive %v shader: %v", shader.stage, err)
		}
	}
}

func TestEmissiveMasked(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, emissiveMaskedShaderSources...)
	if err != nil {
		t.Errorf("Failed to create emissive masked sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate emissive masked %v shader: %v", shader.stage, err)
		}
	}
}

func TestBotEmissive(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, botEmissiveShaderSources...)
	if err != nil {
		t.Errorf("Failed to create bot emissive sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate bot emissive %v shader: %v", shader.stage, err)
		}
	}
}

func TestFallback(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, fallbackShaderSources...)
	if err != nil {
		t.Errorf("Failed to create fallback sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate fallback %v shader: %v", shader.stage, err)
		}
	}
}

func TestLut(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, lutShaderSources...)
	if err != nil {
		t.Errorf("Failed to create lut sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate lut %v shader: %v", shader.stage, err)
		}
	}
}

func TestLutBake(t *testing.T) {
	fs := &bakeFS{
		FS: unitPreviewShaderCode,
	}
	shaders, err := CreateProgramFromSources(fs, lutShaderSources...)
	if err != nil {
		t.Errorf("Failed to create lut bake sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate lut bake %v shader: %v", shader.stage, err)
		}
	}
}

// fork (FORK.md 271, 272)
func TestHead(t *testing.T) {
	for _, kind := range []headKind{skinHeadKind, eyeKind} {
		for name, fsys := range map[string]fs.FS{kind.name: unitPreviewShaderCode, kind.name + " bake": &bakeFS{FS: unitPreviewShaderCode}} {
			shaders, err := CreateProgramFromSources(fsys, kind.shaders...)
			if err != nil {
				t.Errorf("Failed to create %v sources: %v", name, err)
			}
			for _, shader := range shaders {
				if err := shader.validate(); err != nil {
					t.Errorf("Failed to validate %v %v shader: %v", name, shader.stage, err)
				}
			}
		}
	}
}

// fork (FORK.md 138)
func TestSkin(t *testing.T) {
	for name, fsys := range map[string]fs.FS{"skin": unitPreviewShaderCode, "skin bake": &bakeFS{FS: unitPreviewShaderCode}} {
		shaders, err := CreateProgramFromSources(fsys, skinShaderSources...)
		if err != nil {
			t.Errorf("Failed to create %v sources: %v", name, err)
		}
		for _, shader := range shaders {
			if err := shader.validate(); err != nil {
				t.Errorf("Failed to validate %v %v shader: %v", name, shader.stage, err)
			}
		}
	}
}

func TestRock(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, rockShaderSources...)
	if err != nil {
		t.Errorf("Failed to create rock sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate rock %v shader: %v", shader.stage, err)
		}
	}
}

func TestVista(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, vistaShaderSources...)
	if err != nil {
		t.Errorf("Failed to create vista sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate vista %v shader: %v", shader.stage, err)
		}
	}
}

func TestTerrain(t *testing.T) { // fork (FORK.md 153)
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, terrainShaderSources...)
	if err != nil {
		t.Errorf("Failed to create terrain sources: %v", err)
	}
	for _, shader := range shaders {
		if err := shader.validate(); err != nil {
			t.Errorf("Failed to validate terrain %v shader: %v", shader.stage, err)
		}
	}
}

func TestDecal(t *testing.T) { // fork (FORK.md 155)
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, decalShaderSources...)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range shaders {
		if err := s.validate(); err != nil {
			t.Errorf("decal %v: %v", s.stage, err)
		}
	}
}

func TestNormalVis(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, normalVisShaderSources...)
	if err != nil {
		t.Errorf("Failed to create normal vis sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate normal vis %v shader: %v", shader.stage, err)
		}
	}
}

func TestSpeedtreeNormalVis(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, speedtreeNormalVisShaderSources...)
	if err != nil {
		t.Errorf("Failed to create speedtree normal vis sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate speedtree normal vis %v shader: %v", shader.stage, err)
		}
	}
}

func TestSign(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, signShaderSources...)
	if err != nil {
		t.Errorf("Failed to create sign sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate sign %v shader: %v", shader.stage, err)
		}
	}
}

func TestSpeedtree(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, speedtreeShaderSources...)
	if err != nil {
		t.Errorf("Failed to create speedtree sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate speedtree %v shader: %v", shader.stage, err)
		}
	}
}

func TestSpeedtreeUnit(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, speedtreeUnitShaderSources...)
	if err != nil {
		t.Errorf("Failed to create speedtree unit sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate speedtree unit %v shader: %v", shader.stage, err)
		}
	}
}

func TestStandard(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, standardShaderSources...)
	if err != nil {
		t.Errorf("Failed to create standard sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate standard %v shader: %v", shader.stage, err)
		}
	}
}

func TestWireframe(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, wireframeShaderSources...)
	if err != nil {
		t.Errorf("Failed to create wireframe sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate wireframe %v shader: %v", shader.stage, err)
		}
	}
}

func TestPacked(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, packedShaderSources...)
	if err != nil {
		t.Errorf("Failed to create packed sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate packed %v shader: %v", shader.stage, err)
		}
	}
}

func TestGlowFX(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, glowFXShaderSources...)
	if err != nil {
		t.Errorf("Failed to create glowfx sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate glowfx %v shader: %v", shader.stage, err)
		}
	}
}

func TestPlanet(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, planetShaderSources...)
	if err != nil {
		t.Errorf("Failed to create planet sources: %v", err)
	}
	for _, shader := range shaders {
		err := shader.validate()
		if err != nil {
			t.Errorf("Failed to validate planet %v shader: %v", shader.stage, err)
		}
	}
}

func TestHD1(t *testing.T) {
	for _, look := range []hd1Look{hd1Surface, hd1Ground} {
		shaders, err := CreateProgramFromSources(unitPreviewShaderCode, look.sources...)
		if err != nil {
			t.Errorf("Failed to create %v: %v", look.sources, err)
		}
		for _, shader := range shaders {
			if err := shader.validate(); err != nil {
				t.Errorf("Failed to validate %v %v shader: %v", look.sources, shader.stage, err)
			}
		}
		for i, name := range look.maps {
			if !bytes.Contains(shaders[2].source, []byte("sampler2D "+name+";")) {
				t.Errorf("%v: map %v (%v) isn't declared", look.sources, i, name)
			}
		}
		for _, setting := range look.settings {
			if !bytes.Contains(shaders[2].source, []byte(" "+setting.name+";")) && !bytes.Contains(shaders[0].source, []byte(" "+setting.name+";")) {
				t.Errorf("%v: setting %v isn't declared", look.sources, setting.name)
			}
		}
	}
}
