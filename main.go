package main

import (
	"embed"
	"fmt"
	"os"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"mediavault/internal/config"
	"mediavault/internal/paths"
	"mediavault/internal/update"
)

const (
	singleInstanceID  = "com.mediavault.desktop.single-instance.v1"
	preLaunchLockName = `Local\MediaVault.PreLaunchPrimary.v1`
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// 0. Nếu vừa khởi động lại sau khi tự cập nhật, chờ tiến trình cũ thoát hẳn
	// trước khi lấy khóa SingleInstanceLock và mở SQLite.
	if waitPID, ok := update.ParseWaitPID(os.Args); ok {
		_ = update.WaitForProcessExit(waitPID, 15*time.Second)
	} else if update.HasPostUpdateFlag(os.Args) {
		// Tương thích khi nâng cấp từ bản cũ (v1.0.0 / v1.0.1) chưa truyền --wait-pid.
		time.Sleep(400 * time.Millisecond)
	}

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

	// 2b. Chỉ xác nhận là tiến trình chính (primary instance) bằng named mutex trên Windows
	// TRƯỚC khi dọn data/webview/, để lần mở thứ 2 không bao giờ xóa cache của cửa sổ đang chạy.
	isPrimary, releasePrimaryLock := paths.TryAcquirePrimaryInstanceLock(preLaunchLockName)
	defer releasePrimaryLock()

	// Nếu người dùng đã yêu cầu xóa sạch cache WebView từ phiên trước, dọn sạch data/webview/
	// TRƯỚC khi khởi tạo WebView2 để không bị Windows khóa file.
	if isPrimary {
		if cfg, cfgErr := config.Load(appPaths.ConfigPath); cfgErr == nil && cfg.ClearWebViewOnStart {
			res := paths.PurgeWebViewDir(appPaths.WebviewDir)
			if res.RemainingLocked == 0 {
				cfg.ClearWebViewOnStart = false
				_ = config.Save(appPaths.ConfigPath, cfg)
			}
		}
	}

	// Database được mở trong app.startup (sau khi SingleInstanceLock xác nhận đây là cửa sổ duy nhất)
	// để lần mở thứ 2 không đụng vào library.db rồi thoát ngay.
	app := NewApp(appPaths, nil, webViewVer, 0)

	// 3. Mở cửa sổ Wails v2 (tối thiểu 1100x650, chỉ cho phép 1 cửa sổ duy nhất).
	err = wails.Run(&options.App{
		Title:            "MediaVault",
		Width:            1280,
		Height:           780,
		MinWidth:         1100,
		MinHeight:        650,
		BackgroundColour: options.NewRGBA(20, 20, 22, 255), // #141416 (Dark Mode --bg-main)
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               singleInstanceID,
			OnSecondInstanceLaunch: app.onSecondInstanceLaunch,
		},
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: newCoversHandler(appPaths.CoversDir),
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewUserDataPath: appPaths.WebviewDir,
		},
	})
	if err != nil {
		app.shutdown(nil)
		paths.ShowFatalErrorDialog("MediaVault — Lỗi khởi chạy", fmt.Sprintf("Không thể mở ứng dụng:\n%v", err))
		os.Exit(1)
	}

	// 4. Sau khi cửa sổ chính đã đóng hẳn (WebView2 đã thoát), tự động dọn cache WebView2
	// để thư mục data/webview/ không bị phình dung lượng theo thời gian.
	if app.wasPrimaryInstance() {
		if cfg, cfgErr := config.Load(appPaths.ConfigPath); cfgErr == nil && cfg.ClearWebViewOnStart {
			res := paths.PurgeWebViewDir(appPaths.WebviewDir)
			if res.RemainingLocked == 0 {
				cfg.ClearWebViewOnStart = false
				_ = config.Save(appPaths.ConfigPath, cfg)
			}
		} else {
			paths.CleanWebViewCache(appPaths.WebviewDir)
		}
	}
}
