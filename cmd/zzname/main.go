package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	sstr "github.com/xypwn/filediver/stingray/strings"
)

func main() {
	dd, err := stingray.OpenDataDir(context.Background(), os.Args[1], nil)
	if err != nil { panic(err) }
	m := sstr.LoadLanguageMap(dd, stingray.Sum("us").Thin())
	sets, _ := datalib.LoadArmorSetArray(m, nil)
	for _, s := range sets {
		if s.Type != datalib.KitCape { continue }
		if len(os.Args) > 2 && !strings.Contains(strings.ToLower(s.Name), os.Args[2]) { continue }
		for u, d := range s.UnitMetadata {
			fmt.Printf("%d\t%s\tunit %x mask %x lut %x capelut %x sheet %x\n", s.Id.Value, s.Name, u.Value, d.DecalScalarFields.Value, d.MaterialLut.Value, d.CapeLut.Value, d.DecalSheet.Value)
		}
	}
}
