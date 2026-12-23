//go:build !windows

package update

import (
	"strconv"
	"strings"
	"time"
)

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

func HasPostUpdateFlag(args []string) bool {
	for _, a := range args {
		if a == "--post-update" {
			return true
		}
	}
	return false
}

func WaitForProcessExit(_ int, _ time.Duration) error {
	return nil
}
