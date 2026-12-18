//go:build windows

package updates

import (
	"errors"
	"golang.org/x/sys/windows"
	"time"
)

func replaceFile(from, to string) error {
	a, e := windows.UTF16PtrFromString(from)
	if e != nil {
		return e
	}
	b, e := windows.UTF16PtrFromString(to)
	if e != nil {
		return e
	}
	// A native messaging one-shot version query may temporarily hold
	// the old executable. Retry the same atomic move, not the transaction.
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := windows.MoveFileEx(a, b, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
		if err == nil || time.Now().After(deadline) || (!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_LOCK_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
			return err
		}
		time.Sleep(75 * time.Millisecond)
	}
}
