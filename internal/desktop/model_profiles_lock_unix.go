//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package desktop

import (
	"errors"
	"os"
	"syscall"
)

func lockModelProfiles(file *os.File) (func(), error) {
	fd := int(file.Fd())
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errModelProfilesConflict
		}
		return nil, errModelProfilesUnavailable
	}
	return func() { _ = syscall.Flock(fd, syscall.LOCK_UN) }, nil
}
