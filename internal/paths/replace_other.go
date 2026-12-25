//go:build !windows

package paths

import "os"

// ReplaceFileAtomic thay thế dest bằng tmpSrc theo kiểu đổi tên nguyên tử.
func ReplaceFileAtomic(tmpSrc, dest string) error {
	return os.Rename(tmpSrc, dest)
}
