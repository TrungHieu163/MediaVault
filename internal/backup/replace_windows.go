//go:build windows

package backup

import (
	"golang.org/x/sys/windows"
)

// replaceFileAtomic thay thế dest bằng tmpSrc trên Windows qua MoveFileEx với cờ
// MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH.
// Không bao giờ xóa dest trước: nếu thay thế thất bại (vd file đích đang bị khóa), dest vẫn còn nguyên.
func replaceFileAtomic(tmpSrc, dest string) error {
	from, err := windows.UTF16PtrFromString(tmpSrc)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dest)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
