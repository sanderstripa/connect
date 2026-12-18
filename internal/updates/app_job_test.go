package updates

import (
	"context"
	"errors"
	"testing"
)

func TestAppUpdateJobUsesActualProgressAndRequiresPreparedRestart(t *testing.T) {
	var job AppUpdateJob
	if job.Status().Phase != "available" {
		t.Fatal(job.Status())
	}
	if err := job.Restart(); err == nil {
		t.Fatal("unprepared restart allowed")
	}
	started := 0
	err := job.Prepare(t.Context(), "v1.5.3", func(_ context.Context, v string, progress func(int64, int64)) (*AppPackage, error) {
		progress(64, 100)
		if p := job.Status(); p.Phase != "downloading" || p.Downloaded != 64 || p.Total != 100 {
			t.Fatal(p)
		}
		progress(100, 100)
		return &AppPackage{Version: "1.5.3"}, nil
	}, func(_ context.Context, p *AppPackage) (func() error, error) {
		if job.Status().Phase != "installing" {
			t.Fatal(job.Status())
		}
		if err := job.Restart(); err == nil {
			t.Fatal("premature restart")
		}
		return func() error { started++; return nil }, nil
	})
	if err != nil || job.Status().Phase != "ready" {
		t.Fatal(err, job.Status())
	}
	if err = job.Restart(); err != nil || started != 1 || job.Status().Phase != "restarting" {
		t.Fatal(err, started, job.Status())
	}
	if err = job.Restart(); err == nil || started != 1 {
		t.Fatal("duplicate restart")
	}
}
func TestAppUpdateJobDoesNotExposeRestartAfterPreparationFailure(t *testing.T) {
	var job AppUpdateJob
	err := job.Prepare(t.Context(), "1.5.3", func(context.Context, string, func(int64, int64)) (*AppPackage, error) {
		return &AppPackage{Version: "1.5.3"}, nil
	}, func(context.Context, *AppPackage) (func() error, error) {
		return nil, errors.New("Chrome has not acknowledged")
	})
	if err == nil || job.Status().Phase != "failed" || job.Status().Error == "" {
		t.Fatal(err, job.Status())
	}
	if err = job.Restart(); err == nil {
		t.Fatal("failed preparation exposed restart")
	}
}
func TestAppUpdateJobRejectsConcurrentPreparationAndWrongVersion(t *testing.T) {
	var job AppUpdateJob
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	download := func(context.Context, string, func(int64, int64)) (*AppPackage, error) {
		close(entered)
		<-release
		return &AppPackage{Version: "1.5.4"}, nil
	}
	prepare := func(context.Context, *AppPackage) (func() error, error) {
		t.Error("wrong version reached installation")
		return nil, nil
	}
	go func() { done <- job.Prepare(t.Context(), "1.5.3", download, prepare) }()
	<-entered
	if err := job.Prepare(t.Context(), "1.5.3", download, prepare); err == nil {
		t.Fatal("overlap accepted")
	}
	close(release)
	if err := <-done; err == nil || job.Status().Phase != "failed" {
		t.Fatal(err, job.Status())
	}
}
