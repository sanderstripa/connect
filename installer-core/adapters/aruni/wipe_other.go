//go:build !windows

package aruni

func scheduleDelete(path string) {
	_ = path
}
