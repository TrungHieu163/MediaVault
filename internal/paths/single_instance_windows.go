//go:build windows

package paths

import (
	"errors"

	"golang.org/x/sys/windows"
)

// TryAcquirePrimaryInstanceLock tạo một Windows named mutex để xác định sớm xem tiến trình hiện tại
// có phải là phiên bản duy nhất (primary instance) hay không, trước khi đụng vào data/webview/.
// Nếu mutex đã tồn tại (đã có cửa sổ MediaVault khác đang chạy), trả về isPrimary = false.
func TryAcquirePrimaryInstanceLock(name string) (bool, func()) {
	noop := func() {}
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return true, noop
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			return false, noop
		}
		// Nếu lỗi hệ thống khác (không phải đã tồn tại), để Wails SingleInstanceLock xử lý tiếp
		// nhưng không đánh dấu chắc chắn là primary cho bước purge trước khi mở cửa sổ.
		return false, noop
	}
	return true, func() {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
}
