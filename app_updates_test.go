package main

import (
	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"testing"
)

func TestLegacyInstallerCannotBeStartedFromUpdateEndpoint(t *testing.T) {
	a := &App{}
	result, e := a.finishUpdate(updates.Result{Version: "v2", Installer: "must-not-be-launched.exe"}, nil)
	if e == nil || result.Installer != "must-not-be-launched.exe" {
		t.Fatal("headless helper attempted to launch setup", e)
	}
}

func TestGeoRollbackIsDisabledAtTheAppEndpoint(t *testing.T) {
	a := &App{}
	if _, err := a.RollbackComponent("geo"); err == nil {
		t.Fatal("Geo rollback exposed through application API")
	}
}
