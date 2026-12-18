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
