//go:build windows

package updates

import (
	"fmt"
	"golang.org/x/sys/windows"
)

func rejectReplacementReparsePoint(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("update path is a reparse point: %s", path)
	}
	return nil
}
