//go:build !windows

package paths

// TryAcquirePrimaryInstanceLock là hàm dự phòng cho hệ điều hành không phải Windows.
func TryAcquirePrimaryInstanceLock(_ string) (bool, func()) {
	return true, func() {}
}
