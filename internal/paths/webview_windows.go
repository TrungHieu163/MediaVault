//go:build windows

package paths

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const webview2ClientGUID = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

// CheckWebView2Installed kiểm tra máy Windows đã cài Microsoft Edge WebView2 Runtime chưa.
func CheckWebView2Installed() (string, error) {
	locations := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + webview2ClientGUID},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webview2ClientGUID},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + webview2ClientGUID},
	}

	for _, loc := range locations {
		k, err := registry.OpenKey(loc.root, loc.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		ver, _, err := k.GetStringValue("pv")
		_ = k.Close()
		ver = strings.TrimSpace(ver)
		if err == nil && ver != "" && ver != "0.0.0.0" {
			return ver, nil
		}
	}

	return "", fmt.Errorf(
		"Máy tính chưa cài Microsoft Edge WebView2 Runtime.\n\n" +
			"MediaVault cần WebView2 để hiển thị giao diện. Hãy tải và cài đặt tại:\n" +
			"https://developer.microsoft.com/en-us/microsoft-edge/webview2/\n\n" +
			"(Chọn bản Evergreen Standalone Installer hoặc Evergreen Bootstrapper rồi mở lại MediaVault.)",
	)
}

// ShowFatalErrorDialog hiển thị hộp thoại lỗi gốc của Windows khi app không thể khởi chạy.
func ShowFatalErrorDialog(title, message string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	msgBox := user32.NewProc("MessageBoxW")

	titlePtr, _ := syscall.UTF16PtrFromString(title)
	msgPtr, _ := syscall.UTF16PtrFromString(message)
	const mbOKError = 0x00000010 // MB_OK | MB_ICONERROR

	_, _, _ = msgBox.Call(
		0,
		uintptr(unsafe.Pointer(msgPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(mbOKError),
	)
}
