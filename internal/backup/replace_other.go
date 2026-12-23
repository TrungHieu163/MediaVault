//go:build !windows

package backup

import "os"

func replaceFileAtomic(tmpSrc, dest string) error {
	return os.Rename(tmpSrc, dest)
}
