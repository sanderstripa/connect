//go:build !windows

package main

import (
	"context"
	"errors"
	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
)

func runStagedApplicationUpdate() bool { return false }
func (a *App) preparePlatformUpdate(context.Context, *updates.AppPackage) (func() error, error) {
	return nil, errors.New("Application updates require Windows")
}

func platformPreviousApp() string { return "" }
func prepareCachedAppPackage(context.Context, string, func(int64, int64)) (*updates.AppPackage, error) {
	return nil, nil
}

func readPlatformUpdateFailure() string { return "" }
