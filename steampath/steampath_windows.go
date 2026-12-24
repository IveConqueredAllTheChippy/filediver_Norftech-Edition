//go:build windows

package steampath

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

func getLibraryfoldersVDFPath() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `SOFTWARE\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	steamPath, _, err := k.GetStringValue("SteamPath")
	if err != nil {
		return "", err
	}
	return filepath.Join(steamPath, "steamapps", "libraryfolders.vdf"), nil
}

// steamRoots returns the folders Steam may be installed in, and the usual names of
// library folders on other drives (fork, FORK.md 127).
func steamRoots() []string {
	var roots []string
	for _, src := range []struct {
		key         registry.Key
		path, value string
	}{
		{registry.CURRENT_USER, `SOFTWARE\Valve\Steam`, "SteamPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"},
	} {
		k, err := registry.OpenKey(src.key, src.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if dir, _, err := k.GetStringValue(src.value); err == nil {
			roots = append(roots, filepath.FromSlash(dir))
		}
		k.Close()
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if dir := os.Getenv(env); dir != "" {
			roots = append(roots, filepath.Join(dir, "Steam"))
		}
	}
	for drive := 'C'; drive <= 'Z'; drive++ {
		dir := string(drive) + `:\SteamLibrary`
		if _, err := os.Stat(dir); err == nil {
			roots = append(roots, dir)
		}
	}
	return roots
}
