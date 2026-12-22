package main

import (
	"embed"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"mediavault/internal/db"
	"mediavault/internal/paths"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// 1. Kiểm tra WebView2 trước khi khởi chạy cửa sổ.
	webViewVer, err := paths.CheckWebView2Installed()
	if err != nil {
		paths.ShowFatalErrorDialog("MediaVault — Thiếu WebView2", err.Error())
		os.Exit(1)
	}

	// 2. Tính đường dẫn data/ theo vị trí file .exe và kiểm tra quyền ghi.
	appPaths, err := paths.Resolve()
	if err != nil {
		paths.ShowFatalErrorDialog("MediaVault — Lỗi đường dẫn", err.Error())
		os.Exit(1)
	}
	if err := appPaths.EnsureAndCheckWritable(); err != nil {
		paths.ShowFatalErrorDialog("MediaVault — Không thể ghi dữ liệu", err.Error())
		os.Exit(1)
	}

	// 3. Mở SQLite database và chạy migration nếu cần (tự sao lưu trước khi nâng cấp).
	store, err := db.Open(appPaths.DBPath, appPaths.BackupsDir)
	if err != nil {
		paths.ShowFatalErrorDialog("MediaVault — Lỗi Database", err.Error())
		os.Exit(1)
	}
	schemaVer, err := store.SchemaVersion()
	if err != nil {
		_ = store.Close()
		paths.ShowFatalErrorDialog("MediaVault — Lỗi Database", err.Error())
		os.Exit(1)
	}

	app := NewApp(appPaths, store, webViewVer, schemaVer)

	// 4. Mở cửa sổ Wails v2 (tối thiểu 1100x650, WebView2 lưu dữ liệu trong data/webview).
	err = wails.Run(&options.App{
		Title:            "MediaVault",
		Width:            1280,
		Height:           780,
		MinWidth:         1100,
		MinHeight:        650,
		BackgroundColour: options.NewRGBA(20, 20, 22, 255), // #141416 (Dark Mode --bg-main)
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: newCoversHandler(appPaths.CoversDir),
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewUserDataPath: appPaths.WebviewDir,
		},
	})
	if err != nil {
		_ = store.Close()
		paths.ShowFatalErrorDialog("MediaVault — Lỗi khởi chạy", fmt.Sprintf("Không thể mở ứng dụng:\n%v", err))
		os.Exit(1)
	}
}
