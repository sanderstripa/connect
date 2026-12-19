//go:build !windows

package core

import "context"

func warmWindowsRouteWorker()                                                   {}
func closeWindowsRouteWorker()                                                  {}
func runWindowsRouteWorker(context.Context, string, func(string)) (bool, error) { return false, nil }
