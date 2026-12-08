//go:build !windows

package gui

import (
	"os/exec"
	"path/filepath"
)

func openPathInDefaultApp(path string) error {
	return exec.Command("xdg-open", path).Start()
}

func revealInFileManager(path string) error {
	return exec.Command("xdg-open", filepath.Dir(path)).Start()
}
