package main

import (
	"log"
	"runtime"

	"fyne.io/systray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"clipshrink/internal/gui"
)

func main() {
	app := gui.NewApp()

	go func() {
		runtime.LockOSThread()
		systray.Run(func() {
			if runtime.GOOS == "windows" {
				systray.SetIcon(gui.TrayIconICO())
			} else {
				systray.SetIcon(gui.TrayIconPNG())
			}
			systray.SetTitle("ClipShrink")
			systray.SetTooltip("ClipShrink")

			mOpen := systray.AddMenuItem("Open ClipShrink", "Show ClipShrink window")
			mQuit := systray.AddMenuItem("Quit", "Quit ClipShrink")

			go func() {
				for {
					select {
					case <-mOpen.ClickedCh:
						app.ShowWindow()
					case <-mQuit.ClickedCh:
						app.RequestQuit()
						return
					}
				}
			}()
		}, func() {})
	}()

	err := wails.Run(&options.App{
		Title:             "ClipShrink",
		Width:             1060,
		Height:            660,
		MinWidth:          860,
		MinHeight:         540,
		Frameless:         true,
		HideWindowOnClose: true,
		Windows: &windows.Options{
			Theme:                             windows.Dark,
			DisableFramelessWindowDecorations: false,
		},
		Linux: &linux.Options{
			Icon: gui.TrayIconPNG(),
		},
		BackgroundColour:  &options.RGBA{R: 11, G: 17, B: 32, A: 255},
		AssetServer: &assetserver.Options{
			Assets:  gui.FrontendAssets,
			Handler: app.PreviewHandler(),
		},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
		},
		OnStartup:     app.Startup,
		OnBeforeClose: app.BeforeClose,
		OnShutdown:    app.Shutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
