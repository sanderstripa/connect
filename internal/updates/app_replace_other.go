//go:build !windows

package updates

func rejectReplacementReparsePoint(string) error { return nil }
