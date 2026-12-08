//go:build !windows

package gui

import (
	"os"
	"path/filepath"
)

func platformGameClipDirs() []string {
	var candidates []string
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return candidates
	}

	candidates = append(candidates, collectOBSProfileDirs(filepath.Join(home, ".config", "obs-studio"))...)
	candidates = append(candidates,
		filepath.Join(home, "Videos"),
		filepath.Join(home, "Videos", "OBS"),
		filepath.Join(home, "Videos", "Clips"),
		filepath.Join(home, "Videos", "ReplaySorcery"),
		filepath.Join(home, "Videos", "gpu-screen-recorder"),
	)
	return candidates
}
