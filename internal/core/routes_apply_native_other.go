//go:build !windows

package core

import "context"

func setupNativeWindowsRoutes(context.Context, *routeContext, TunSettings, func(*routeContext) error, func(string)) (bool, error) {
	return false, nil
}
func teardownNativeWindowsRoutes(*routeContext, func(string)) error { return nil }

func switchNativeWindowsHostRoute(*routeContext, string, bool) error { return nil }
