package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"runtime/debug"
	"strings"

	"rollingthunder/internal/db"
	"rollingthunder/internal/diagnostics"
	"rollingthunder/internal/mcp"
	"rollingthunder/pkg/application"

	wailsapp "github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/build
var assets embed.FS

//go:embed wails.json
var embeddedWailsConfig []byte

type wailsMetadata struct {
	Info struct {
		ProductVersion string `json:"productVersion"`
	} `json:"info"`
}

func productVersionFromWailsConfig(contents []byte) (string, error) {
	var metadata wailsMetadata
	if err := json.Unmarshal(contents, &metadata); err != nil {
		return "", fmt.Errorf("parse wails.json: %w", err)
	}
	version := strings.TrimSpace(metadata.Info.ProductVersion)
	if version == "" {
		return "", fmt.Errorf("wails.json productVersion is empty")
	}
	return version, nil
}

func frontendAssets() fs.FS {
	sub, err := fs.Sub(assets, "frontend/build/app")
	if err == nil {
		if _, statErr := fs.Stat(sub, "index.html"); statErr == nil {
			return sub
		}
	}
	return assets
}

func toWailsFilters(filters []db.FileFilter) []wailsapp.FileFilter {
	result := make([]wailsapp.FileFilter, 0, len(filters))
	for _, filter := range filters {
		result = append(result, wailsapp.FileFilter{
			DisplayName: filter.DisplayName,
			Pattern:     filter.Pattern,
		})
	}
	return result
}

func main() {
	appVersion, versionErr := productVersionFromWailsConfig(embeddedWailsConfig)
	if versionErr != nil {
		appVersion = "0.0.1"
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := mcp.RunCLI(os.Args[2:], appVersion); err != nil {
			fmt.Fprintf(os.Stderr, "rollingthunder mcp: %v\n", err)
			os.Exit(1)
		}
		return
	}

	diagnosticManager := diagnostics.NewManager()
	dbService := db.NewServiceWithDiagnosticsAndVersion(
		diagnosticManager,
		appVersion,
	)
	defer func() {
		if recovered := recover(); recovered != nil {
			_ = diagnosticManager.RecordCrash(
				fmt.Sprintf("Unhandled application panic (%T)", recovered),
				string(debug.Stack()),
			)
			panic(recovered)
		}
	}()

	appCtx, cancelApp := context.WithCancel(context.Background())
	defer cancelApp()

	wailsApplication := wailsapp.New(wailsapp.Options{
		Name:        application.Name,
		Description: "Desktop database workspace",
		Services: []wailsapp.Service{
			wailsapp.NewService(dbService),
		},
		Assets: wailsapp.AssetOptions{
			Handler: wailsapp.AssetFileServerFS(frontendAssets()),
		},
		Mac: wailsapp.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	db.ConfigureDialogHandlers(
		dbService,
		func(_ context.Context, options db.OpenDialogOptions) (string, error) {
			return wailsApplication.Dialog.OpenFileWithOptions(&wailsapp.OpenFileDialogOptions{
				Title:                options.Title,
				Directory:            options.DefaultDirectory,
				Filters:              toWailsFilters(options.Filters),
				CanChooseFiles:       true,
				CanChooseDirectories: false,
				CanCreateDirectories: options.CanCreateDirectories,
				ShowHiddenFiles:      options.ShowHiddenFiles,
				ResolvesAliases:      options.ResolvesAliases,
			}).PromptForSingleSelection()
		},
		func(_ context.Context, options db.OpenDialogOptions) (string, error) {
			return wailsApplication.Dialog.OpenFileWithOptions(&wailsapp.OpenFileDialogOptions{
				Title:                options.Title,
				Directory:            options.DefaultDirectory,
				CanChooseFiles:       false,
				CanChooseDirectories: true,
				CanCreateDirectories: options.CanCreateDirectories,
				ShowHiddenFiles:      options.ShowHiddenFiles,
				ResolvesAliases:      options.ResolvesAliases,
			}).PromptForSingleSelection()
		},
		func(_ context.Context, options db.SaveDialogOptions) (string, error) {
			return wailsApplication.Dialog.SaveFileWithOptions(&wailsapp.SaveFileDialogOptions{
				Title:                options.Title,
				Directory:            options.DefaultDirectory,
				Filename:             options.DefaultFilename,
				Filters:              toWailsFilters(options.Filters),
				CanCreateDirectories: options.CanCreateDirectories,
			}).PromptForSingleSelection()
		},
	)

	db.ConfigureQuitHandler(dbService, wailsApplication.Quit)

	dbService.Start(appCtx)
	wailsApplication.OnShutdown(func() {
		cancelApp()
		dbService.Shutdown(appCtx)
	})

	wailsApplication.Window.NewWithOptions(wailsapp.WebviewWindowOptions{
		Name:             "main",
		Title:            application.Name,
		Width:            1280,
		Height:           820,
		BackgroundColour: wailsapp.NewRGB(27, 38, 54),
		URL:              "/",
	})

	if err := wailsApplication.Run(); err != nil {
		log.Fatal(err)
	}
}
