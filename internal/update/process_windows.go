//go:build windows

package update

import (
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// ParseWaitPID tìm cặp tham số "--wait-pid <pid>" trong danh sách tham số dòng lệnh.
func ParseWaitPID(args []string) (int, bool) {
	for i := 0; i < len(args); i++ {
		if args[i] == "--wait-pid" && i+1 < len(args) {
			if pid, err := strconv.Atoi(strings.TrimSpace(args[i+1])); err == nil && pid > 0 {
				return pid, true
			}
		}
		if strings.HasPrefix(args[i], "--wait-pid=") {
			raw := strings.TrimPrefix(args[i], "--wait-pid=")
			if pid, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && pid > 0 {
				return pid, true
			}
		}
	}
	return 0, false
}

// HasPostUpdateFlag kiểm tra ứng dụng có vừa được khởi động lại sau khi tự cập nhật hay không.
func HasPostUpdateFlag(args []string) bool {
	for _, a := range args {
		if a == "--post-update" {
			return true
		}
	}
	return false
}

// WaitForProcessExit chờ tiến trình cũ (theo PID) thoát hoàn toàn để giải phóng
// khóa SingleInstanceLock, WebView2 và file MediaVault.old.exe trước khi bản mới khởi chạy.
func WaitForProcessExit(pid int, timeout time.Duration) error {
	if pid <= 0 {
		return nil
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// Tiến trình cũ đã thoát sẵn (OpenProcess báo lỗi không tìm thấy PID) -> tiếp tục ngay.
		return nil
	}
	defer windows.CloseHandle(handle)

	ms := uint32(timeout.Milliseconds())
	if timeout <= 0 {
		ms = windows.INFINITE
	}
	event, err := windows.WaitForSingleObject(handle, ms)
	if err != nil {
		return err
	}
	if event == uint32(windows.WAIT_TIMEOUT) {
		return windows.WAIT_TIMEOUT
	}
	return nil
}
