//go:build windows

package gui

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func platformGameClipDirs() []string {
	var candidates []string

	// 1. Windows Known Folder: Videos (My Video) & Xbox Game Bar Captures
	if videos := readRegistryPath(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Shell Folders`, "My Video"); videos != "" {
		candidates = append(candidates, videos)
	}
	if videosExp := readRegistryPath(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, "My Video"); videosExp != "" {
		candidates = append(candidates, expandWindowsEnv(videosExp))
	}
	if captures := readRegistryPath(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Shell Folders`, "{EDC0FE71-98D8-4F4A-B920-C8DC133CB165}"); captures != "" {
		candidates = append(candidates, captures)
	}

	// 2. NVIDIA ShadowPlay / NVIDIA App
	if sp := readRegistryPath(registry.CURRENT_USER, `SOFTWARE\NVIDIA Corporation\Global\ShadowPlay\NVSPCAPS`, "DefaultPathW"); sp != "" {
		candidates = append(candidates, sp)
	}

	// 3. AMD ReLive
	if amd := readRegistryPath(registry.CURRENT_USER, `Software\AMD\DVR`, "CaptureFolder"); amd != "" {
		candidates = append(candidates, amd)
	}

	// 4. Medal.tv & OBS Studio
	if appData := os.Getenv("APPDATA"); appData != "" {
		if medalDir := readMedalClipFolder(filepath.Join(appData, "Medal", "store", "settings.json")); medalDir != "" {
			candidates = append(candidates, medalDir)
		}
		candidates = append(candidates, collectOBSProfileDirs(filepath.Join(appData, "obs-studio"))...)
	}

	// 5. Common fallback locations
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "Videos"),
			filepath.Join(home, "Videos", "Medal"),
			filepath.Join(home, "Videos", "Radeon ReLive"),
			filepath.Join(home, "Videos", "Captures"),
		)
	}
	candidates = append(candidates, `C:\Medal\Clips`, `D:\Medal\Clips`)

	return candidates
}

func readRegistryPath(root registry.Key, subkey, valueName string) string {
	k, err := registry.OpenKey(root, subkey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()

	if s, _, err := k.GetStringValue(valueName); err == nil && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	if b, _, err := k.GetBinaryValue(valueName); err == nil && len(b) >= 2 {
		return DecodeUTF16LE(b)
	}
	return ""
}

func expandWindowsEnv(p string) string {
	if strings.Contains(p, "%USERPROFILE%") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = strings.ReplaceAll(p, "%USERPROFILE%", home)
		}
	}
	return os.ExpandEnv(p)
}
