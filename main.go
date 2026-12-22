package main

import (
	"embed"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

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

	app := NewApp(appPaths, webViewVer)

	// 3. Mở cửa sổ Wails v2 (tối thiểu 1100x650, WebView2 lưu dữ liệu trong data/webview).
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
		OnStartup: app.startup,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewUserDataPath: appPaths.WebviewDir,
		},
	})
	if err != nil {
		paths.ShowFatalErrorDialog("MediaVault — Lỗi khởi chạy", fmt.Sprintf("Không thể mở ứng dụng:\n%v", err))
		os.Exit(1)
	}
}
