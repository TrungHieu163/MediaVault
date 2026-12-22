package main

import (
	"context"

	"mediavault/internal/db"
	"mediavault/internal/paths"
)

const appVersion = "0.1.0"

// AppInfo cung cấp thông tin cơ bản và đường dẫn portable cho giao diện hiển thị.
type AppInfo struct {
	Version         string         `json:"version"`
	WebViewVersion  string         `json:"webViewVersion"`
	DBSchemaVersion int            `json:"dbSchemaVersion"`
	Paths           paths.AppPaths `json:"paths"`
}

// App chứa các hàm Go được Wails đưa sang cho frontend gọi.
type App struct {
	ctx             context.Context
	paths           paths.AppPaths
	store           *db.Store
	webViewVersion  string
	dbSchemaVersion int
}

func NewApp(appPaths paths.AppPaths, store *db.Store, webViewVersion string, dbSchemaVersion int) *App {
	return &App{
		paths:           appPaths,
		store:           store,
		webViewVersion:  webViewVersion,
		dbSchemaVersion: dbSchemaVersion,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) shutdown(_ context.Context) {
	if a.store != nil {
		_ = a.store.Close()
	}
}

// GetAppInfo trả về phiên bản app, phiên bản schema DB và các đường dẫn thư mục data/ đang dùng.
func (a *App) GetAppInfo() AppInfo {
	return AppInfo{
		Version:         appVersion,
		WebViewVersion:  a.webViewVersion,
		DBSchemaVersion: a.dbSchemaVersion,
		Paths:           a.paths,
	}
}
