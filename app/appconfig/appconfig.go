package appconfig

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/xypwn/filediver/config"
)

//go:embed planets.txt
var planets []byte

var ConfigFields *config.FieldSet

func init() {
	ConfigFields = config.MustFields(Config{})
	var _ = GetTypeFormats(Config{}) // config sanity check (see GetTypeFormats)

	planetsScanner := bufio.NewScanner(bytes.NewReader(planets))
	ConfigFields.ByName["Planet.Name"].Options = []string{"<none>"}
	for planetsScanner.Scan() {
		ConfigFields.ByName["Planet.Name"].Options = append(ConfigFields.ByName["Planet.Name"].Options, planetsScanner.Text())
	}

}

// This is the central config structure used in the GUI
// and CLI.
// Tags starting with "t:" are custom and used to
// identify which game file types the category
// is targeting.
type Config struct {
	Gamedir string `cfg:"short=g tags=directory default=<auto-detect> help='Helldivers 2 game directory, or a game version archive (chunk store with index and chunks folders)'"`
	Build   string `cfg:"default=<newest> help='only with a game version archive as game directory: the build to open, e.g. 2024-02-28 (any unique start of its date)'"`
	Audio   struct {
		Format string `cfg:"options=ogg,wav,aac,mp3,wwise,raw help='common media formats: ogg,wav,aac,mp3; wwise to extract as wem/bnk'"`
	} `cfg:"tags=t:wwise_stream,t:wwise_bank help='audio collections/streams'"`
	Video struct {
		Format string `cfg:"options=bk2,mp4,raw help='bk2 is the raw Bink video as stored (.bik or .bk2; use RAD Video Tools to convert); mp4 has artifacts due to incomplete decoder implementation and does not work for Bink 2'"`
	} `cfg:"tags=t:bik,t:bk2 help='video streams'"`
	Texture struct {
		Format string `cfg:"options=png,dds,raw"`
	} `cfg:"tags=t:texture"`
	Unit struct {
		SingleFile            bool   `cfg:"help='combine all units into a single blend/glb file'"`
		ImageFormat           string `cfg:"tags=advanced options=png,jpeg"`
		PngCompression        string `cfg:"tags=advanced depends=Unit.ImageFormat=png options=default,none,fast,best"`
		JpegQuality           int    `cfg:"tags=advanced depends=Unit.ImageFormat=jpeg range=1...100 default=90"`
		AllTextures           bool   `cfg:"tags=advanced help='include all referenced textures, including wounds, marks etc. and unknown ones'"`
		AccurateOnly          bool   `cfg:"tags=advanced"`
		SampleAnimations      bool   `cfg:"help='write evenly spaced keys instead of the game\\'s own keys'"`
		AnimationSampleRate   int    `cfg:"depends=Unit.SampleAnimations range=12...144 default=30"`
		CubicAnimations       bool   `cfg:"tags=advanced depends=Unit.SampleAnimations=false help='write the game\\'s own curves as cubic glTF curves. Not for Blender: it drops their slopes and moves unevenly'"`
		EntityName            string `cfg:"tags=advanced help='Defaults to unit name when not provided, can be used to override what entity is used to source skins'"`
		EntityOverrideDefault bool   `cfg:"tags=advanced help='Use the first material swap material slot value as the default material, otherwise use it as a variant'"`
	} `cfg:"help='general unit settings, affects materials, models and animations'"`
	Material struct {
		Format         string `cfg:"options=blend,glb,folder,raw help='material export format; folder dumps all referenced textures and shaders (if enabled in advanced settings) into a folder'"`
		TexturesFormat string `cfg:"depends=Material.Format=folder options=png,dds help='format of individual textures if Format is folder'"`
		ShaderFormat   string `cfg:"tags=advanced depends=Material.Format=folder options=none,dxbc,glsl help='material shader export format; if set to either dxbc or glsl will dump the shaders for the material in that format in the shaders/ subdirectory of the material folder'"`
	} `cfg:"tags=t:material help='see unit options'"`
	Model struct {
		Format                    string `cfg:"options=blend,glb,gltf,stl,raw help='model export format; stl is for 3D printers: one closed model with the fine detail as real shape, but no colours, bones or animations'"`
		PrintSize                 int    `cfg:"depends=Model.Format=stl range=10...2000 default=150 help='longest side of the print in millimetres'"` // fork (FORK.md 287)
		IncludeLODS               bool   `cfg:"help='include meshes of all levels-of-detail'"`
		IncludeGibs               bool   `cfg:"help='include meshes with gib materials'"`
		EnableAnimations          bool   `cfg:"help='export model animations, can take much longer'"`
		EnableAnimationController bool   `cfg:"tags=advanced depends=Model.EnableAnimations help='export model animation controller, can take even longer and will add many constraints to the output blend file'"`
		JoinComponents            bool   `cfg:"tags=advanced help='join UDIM components'"`
		BoundingBoxes             bool   `cfg:"tags=advanced help='export model bounding boxes'"`
		NoBones                   bool   `cfg:"tags=advanced help='don\\'t include bones'"`
	} `cfg:"tags=t:unit,t:geometry_group help='see unit options'"`
	Animation struct {
		Format       string `cfg:"options=json,raw"`
		Glob         string `cfg:"tags=advanced help='Glob format - select all animation files matching the given glob' default=*"`
		InternalGlob string `cfg:"hidden default=*"` // used to select animation for extraction in the animation selector mode of the state machine preview
		State        string `cfg:"tags=advanced help='Glob format - select all states matching the given glob' default=*"`
		GroupMask    uint32 `cfg:"tags=advanced help='Select all states that have group ids with all bits in this mask set' default=0"`
	} `cfg:"tags=t:animation,t:state_machine help='see unit options'"`
	// fork (FORK.md 157): all but Format
	Level struct {
		Format     string `cfg:"options=model,json,raw"`
		Destroyed  bool   `cfg:"help='export the wrecked version of the things that have one'"`
		Enemy      string `cfg:"options=auto,none,bugs,bots,illuminate help='whose things to export where the level has some for several enemies'"`
		Difficulty int    `cfg:"range=1...10 default=7 help='mission difficulty; some levels have more things on higher ones'"`
		NoDecals   bool   `cfg:"help='leave out the blood, scorch marks, dirt and signs lying on the walls and the ground'"`
		Markers    bool   `cfg:"tags=advanced help='also export the shapes of hidden helpers, such as trigger boxes and spawn markers'"`
		AllLayers  bool   `cfg:"tags=advanced help='export every layer, also those for other planets, enemies and difficulties, on top of each other'"`
	} `cfg:"tags=t:level help='how levels are exported; prefabs too, but for Format'"`
	Prefab struct {
		Format string `cfg:"options=model,json,raw"`
	} `cfg:"tags=t:prefab help='Prefab specific settings'"`
	Text struct {
		Format string `cfg:"options=json,raw"`
	} `cfg:"tags=t:strings,t:package,t:bones help='only-text-exportable formats'"`
	ShadingEnvironment struct {
		Format string `cfg:"options=json,raw"`
	} `cfg:"tags=t:entity,t:shading_environment_mapping,t:shading_environment help='Shading environment configuration file export settings'"`
	SpeedTree struct {
		Format string `cfg:"options=model,json,raw"`
	} `cfg:"tags=t:speedtree help='Tree model export format'"`
	XAML struct {
		Format string `cfg:"options=svg,xaml,raw"`
	} `cfg:"tags=t:xaml help='XAML can be opened as XAML in Noesis Studio; only XAML files of type ResourceDictionary which contain vector graphics can be exported as SVG'"`
	// fork (FORK.md 211-215): formats for types that used to come out raw
	Physics struct {
		Format string `cfg:"options=model,json,raw help='model: the collision shapes as .glb plus a list of them as .json; json: only the list'"`
	} `cfg:"tags=t:physics help='Collision shapes of units'"`
	Font struct {
		Format     string `cfg:"options=png,raw help='png: fonts as a picture, a BMFont table (.fnt) and a list (.json); texture atlases as one picture per icon and a list (.tsv)'"`
		Characters bool   `cfg:"depends=Font.Format=png help='also write every character of a font as its own picture (up to 3,000 files per font)'"`
	} `cfg:"tags=t:font,t:texture_atlas help='Fonts and the icon sheets of the interface'"`
	Data struct {
		Format string `cfg:"options=readable,raw help='readable: .txt, .tsv or .json, whichever fits the type'"`
	} `cfg:"tags=t:camera_shake,t:hash_lookup,t:geleta,t:wwise_properties,t:network_config,t:havok_physics_properties,t:havok_ai_properties,t:ik_skeleton,t:cloth,t:vector_field,t:renderable help='Camera shakes, lookup tables, level tags, sound event settings, surface materials, ragdolls, cloth'"`
	Raw struct {
		Format string `cfg:"options=separate,combined,main,stream,gpu help='how to handle the different file sub-types (each file may have a main, stream and GPU file)'"`
	} `cfg:"help='applies to any file without an available extractor or \"raw\" as the selected format'"`
	Planet struct {
		Name string `cfg:"help='Name of planet to use for asset customization' truncate"`
		City bool   `cfg:"help='Use city-specific overrides'"`
	} `cfg:"help='Apply overrides from a specific planet to the exported assets'"`
}

// ForPrinting switches off what makes no sense in an .stl file: other levels of detail and gibs would
// stand inside the model, and one file for everything would pile all models up in one spot.
// (fork, FORK.md 287)
func (c Config) ForPrinting() Config {
	if c.Model.Format == "stl" {
		c.Model.IncludeLODS, c.Model.IncludeGibs, c.Model.EnableAnimations, c.Model.BoundingBoxes = false, false, false, false
		c.Unit.SingleFile = false
	}
	return c
}

// Config must be comparable
var _ = Config{} == Config{}

// Replaces c with preferences in JSON file specified by path.
// Leaves c unchanged if an error occurs. If the file isn't present,
// attempts to write the current state of p to the file.
func (c *Config) Load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return c.Save(path)
		}
		return err
	}
	newC := *c
	if err := json.Unmarshal(b, &newC); err != nil {
		return err
	}
	*c = newC
	return nil
}

func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path),
		os.ModePerm); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0666)
}

var Extractable = map[string]bool{
	"wwise_stream":   true,
	"wwise_bank":     true,
	"bik":            true,
	"material":       true,
	"texture":        true,
	"unit":           true,
	"speedtree":      true,
	"geometry_group": true,
	"prefab":         true,
	"level":          true,
	"state_machine":  true,
	"animation":      true,
	"strings":        true,
	"package":        true,
	"bones":          true,
	"ttf":            true,
	"otf":            true,
	"xaml":           true,
	"timpani_bank":   true, // fork (FORK.md 125)
	// fork (FORK.md 101-103): own export formats
	"config":                      true,
	"render_config":               true,
	"runtime_font":                true,
	"mouse_cursor":                true,
	"shader_library":              true,
	"shader_library_group":        true,
	"wwise_dep":                   true,
	"wwise_metadata":              true,
	"lua":                         true,
	"physics":                     true,
	"ragdoll_profile":             true,
	"entity":                      true,
	"ah_bin":                      true,
	"shading_environment":         true,
	"shading_environment_mapping": true,
	// fork (FORK.md 212-215)
	"font":                     true, // also the first game's (FORK.md 130)
	"texture_atlas":            true,
	"camera_shake":             true,
	"hash_lookup":              true,
	"geleta":                   true,
	"wwise_properties":         true,
	"network_config":           true,
	"havok_physics_properties": true,
	"havok_ai_properties":      true,
	"ik_skeleton":              true,
	"cloth":                    true,
	"vector_field":             true,
	"renderable":               true,
}

// GetTypeFormats maps each affected type
// (denoted by t:<type> tag in config struct) to
// the selected format.
// Panics if two different t: tags reference the
// same type.
func GetTypeFormats(extrCfg Config) map[string]string {
	val := reflect.ValueOf(extrCfg)

	formatByType := map[string]string{}
	for _, f := range ConfigFields.Fields {
		if !f.IsCategory {
			continue
		}
		formatFieldName := f.Name + ".Format"
		if _, ok := ConfigFields.ByName[formatFieldName]; !ok {
			continue
		}
		v := val
		for name := range strings.SplitSeq(formatFieldName, ".") {
			v = v.FieldByName(name)
		}
		if v.Kind() != reflect.String {
			continue
		}
		format := v.String()
		for _, tag := range f.Tags {
			if after, ok := strings.CutPrefix(tag, "t:"); ok {
				if _, exists := formatByType[after]; exists {
					panic("GetTypeFormats: game file type " + after + " referenced by multiple categories")
				}
				formatByType[after] = format
			}
		}
	}
	return formatByType
}
