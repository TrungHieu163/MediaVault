//go:build windows

package paths

import "golang.org/x/sys/windows"

// ReplaceFileAtomic thay thế dest bằng tmpSrc trên Windows qua MoveFileExW với cờ
// MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH (không bao giờ xóa dest trước).
func ReplaceFileAtomic(tmpSrc, dest string) error {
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
