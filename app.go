package main

import (
	"context"

	"mediavault/internal/paths"
)

const appVersion = "0.1.0"

// AppInfo cung cấp thông tin cơ bản và đường dẫn portable cho giao diện hiển thị.
type AppInfo struct {
	Version        string         `json:"version"`
	WebViewVersion string         `json:"webViewVersion"`
	Paths          paths.AppPaths `json:"paths"`
}

// App chứa các hàm Go được Wails đưa sang cho frontend gọi.
type App struct {
	ctx            context.Context
	paths          paths.AppPaths
	webViewVersion string
}

func NewApp(appPaths paths.AppPaths, webViewVersion string) *App {
	return &App{
		paths:          appPaths,
		webViewVersion: webViewVersion,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// GetAppInfo trả về phiên bản app và các đường dẫn thư mục data/ đang dùng.
func (a *App) GetAppInfo() AppInfo {
	return AppInfo{
		Version:        appVersion,
		WebViewVersion: a.webViewVersion,
		Paths:          a.paths,
	}
}
