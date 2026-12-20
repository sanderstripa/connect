package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (a *App) GetUpdateStatus(id string, check, preview bool) (updates.Component, error) {
	if a.remote != nil {
		var result updates.Component
		e := a.remote.call("GetUpdateStatus", []any{id, check, preview}, &result)
		return result, e
	}
	result, err := a.backend.GetUpdateStatus(id, check, preview)
	if id == "app" && err == nil {
		if previous := platformPreviousApp(); previous != "" {
			result.Previous = previous
		}
	}
	return result, err
}
func (a *App) UpdateComponent(id, version string) (updates.Result, error) {
	if id == "app" {
		return updates.Result{Version: version}, a.PrepareApplicationUpdate(version)
	}
	var result updates.Result
	var err error
	if a.remote != nil {
		err = a.remote.call("UpdateComponent", []any{id, version}, &result)
	} else {
		result, err = a.backend.UpdateComponent(id, version)
	}
	return a.finishUpdate(result, err)
}
func (a *App) finishUpdate(result updates.Result, err error) (updates.Result, error) {
	if err != nil {
		return result, err
	}
	// Application updates must go through the staged restart transaction.
	if result.Installer != "" {
		return result, fmt.Errorf("Legacy graphical update installer is disabled")
	}

	return result, nil
}
func (a *App) RollbackComponent(id string) (updates.Result, error) {
	if id == "geo" {
		return updates.Result{}, fmt.Errorf("GeoIP / GeoSite rollback is disabled")
	}
	if id == "app" {
		status, err := a.GetUpdateStatus(id, false, false)
		if err != nil {
			return updates.Result{}, err
		}
		if status.Previous == "" {
			return updates.Result{}, fmt.Errorf("Previous application version unavailable")
		}
		return a.UpdateComponent(id, status.Previous)
	}
	var result updates.Result
	var e error
	if a.remote != nil {
		e = a.remote.call("RollbackComponent", []any{id}, &result)
	} else {
		result, e = a.backend.RollbackComponent(id)
	}
	return a.finishUpdate(result, e)
}

func (a *App) GetApplicationUpdateProgress() (updates.AppUpdateProgress, error) {
	if a.remote != nil {
		var p updates.AppUpdateProgress
		err := a.remote.call("GetApplicationUpdateProgress", nil, &p)
		return p, err
	}
	p := a.appUpdate.Status()
	if p.Phase == "available" {
		a.updateFailureOnce.Do(func() {
			if message := readPlatformUpdateFailure(); message != "" {
				p.Phase = "failed"
				p.Error = message
			}
		})
	}
	return p, nil
}
func (a *App) PrepareApplicationUpdate(version string) error {
	if a.remote != nil {
		return a.remote.call("PrepareApplicationUpdate", []any{version}, nil)
	}
	if a.backend == nil {
		return fmt.Errorf("Application backend is unavailable")
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	m := updates.New(filepath.Join(root, "connect-components"), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	download := func(ctx context.Context, version string, progress func(int64, int64)) (*updates.AppPackage, error) {
		if p, err := prepareCachedAppPackage(ctx, version, progress); p != nil || err != nil {
			return p, err
		}
		return m.PrepareAppPackage(ctx, version, progress)
	}
	return a.appUpdate.Prepare(ctx, version, download, a.preparePlatformUpdate)
}
func (a *App) RestartApplicationUpdate() error {
	var err error
	if a.remote != nil {
		err = a.remote.call("RestartApplicationUpdate", nil, nil)
	} else {
		err = a.appUpdate.Restart()
	}
	if err == nil && application.Get() != nil {
		go func() {
			time.Sleep(150 * time.Millisecond)
			if app := application.Get(); app != nil {
				app.Event.Emit("tray:quit")
			}
		}()
	}
	return err
}
