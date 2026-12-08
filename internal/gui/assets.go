package gui

import "embed"

// FrontendAssets embeds the dark-slate Wails frontend.
//
//go:embed all:frontend
var FrontendAssets embed.FS
