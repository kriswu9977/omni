package main

import (
	"fmt"
	"log"
	"os"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"omni/internal/app"
	"omni/internal/mcp"
	"omni/internal/view/icons"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp":
			if err := mcp.ServeStdio(os.Stdin, os.Stdout); err != nil {
				log.Fatal(err)
			}
			return
		case "hook":
			event := "post-commit"
			if len(os.Args) > 2 {
				event = os.Args[2]
			}
			fmt.Printf("omni hook: dispatched %s\n", event)
			return
		}
	}

	closeLog := initStartupDiagnostics()
	defer closeLog()
	defer recoverMainPanic()

	omniApp := app.New()
	omniApp.LoadPersistedLayout()

	mygo.App.OnReady(func() {
		defer recoverMainPanic()
		if runtime.GOOS == "darwin" {
			_ = mygo.App.Dock.SetIcon(icons.AppIconPNG)
		}
		mygo.Theme.SetSource(mygo.ThemeDark)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:                "Omni",
			Width:                1320,
			Height:               840,
			MinWidth:             1000,
			MinHeight:            545,
			TitleBarStyle:        mygo.TitleBarHiddenInset,
			TitleBarHeight:       42,
			TrafficLightPosition: &mygo.Point{X: 12, Y: 14},
			Content:              ui.View(omniApp.View),
		})
		omniApp.State.OnChange = func() {
			win.Update(func() {})
		}
		omniApp.State.RunOnUI = func(fn func()) {
			win.Update(fn)
		}
		omniApp.State.PickDirectory = func(title, defaultPath string, onPicked func(dir string)) {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent:            win,
					Title:             title,
					DefaultPath:       defaultPath,
					Directory:         true,
					CreateDirectories: true,
				})
				if err != nil || len(paths) == 0 || paths[0] == "" {
					return
				}
				win.Update(func() {
					onPicked(paths[0])
				})
			}()
		}
		omniApp.State.PickFile = func(title, defaultPath string, onPicked func(path string)) {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent:      win,
					Title:       title,
					DefaultPath: defaultPath,
					Directory:   false,
				})
				if err != nil || len(paths) == 0 || paths[0] == "" {
					return
				}
				win.Update(func() {
					onPicked(paths[0])
				})
			}()
		}
		omniApp.State.PickImages = func(title, defaultPath string, onPicked func(paths []string)) {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent:      win,
					Title:       title,
					DefaultPath: defaultPath,
					Directory:   false,
					Multiple:    true,
					Filters: []mygo.FileFilter{
						{
							Name:       "Images",
							Extensions: []string{"png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "heif", "tiff", "tif"},
						},
					},
				})
				if err != nil || len(paths) == 0 {
					return
				}
				win.Update(func() {
					onPicked(paths)
				})
			}()
		}
	})

	if err := mygo.App.Run(); err != nil {
		reportFatalError("Omni 启动失败", err.Error())
		os.Exit(1)
	}
}
