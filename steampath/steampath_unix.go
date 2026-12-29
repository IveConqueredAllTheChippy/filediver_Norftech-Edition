//go:build !windows

package steampath

import (
	"path/filepath"

	"github.com/adrg/xdg"
)

func getLibraryfoldersVDFPath() (string, error) {
	return filepath.Join(xdg.DataHome, "Steam", "steamapps", "libraryfolders.vdf"), nil
}

// steamRoots returns the folders Steam may be installed in (fork, FORK.md 127).
func steamRoots() []string {
	return []string{
		filepath.Join(xdg.DataHome, "Steam"),
		filepath.Join(xdg.Home, ".steam", "steam"),
	}
}
