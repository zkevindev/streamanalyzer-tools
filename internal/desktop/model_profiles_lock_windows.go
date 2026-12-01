package desktop

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func lockModelProfiles(file *os.File) (func(), error) {
	handle := windows.Handle(file.Fd())
	var offset windows.Overlapped
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err := windows.LockFileEx(handle, flags, 0, 1, 0, &offset); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errModelProfilesConflict
		}
		return nil, errModelProfilesUnavailable
	}
	return func() { _ = windows.UnlockFileEx(handle, 0, 1, 0, &offset) }, nil
}
