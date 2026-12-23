//go:build windows

package aruni

import (
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func scheduleDelete(path string) {
	_ = filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if moveErr := windows.MoveFileEx(windows.StringToUTF16Ptr(p), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT); moveErr != nil {
			log.Printf("aruni uninstall: could not schedule deletion of %s: %v", p, moveErr)
		}
		return nil
	})
	if moveErr := windows.MoveFileEx(windows.StringToUTF16Ptr(path), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT); moveErr != nil {
		log.Printf("aruni uninstall: could not schedule deletion of %s: %v", path, moveErr)
	}
}
