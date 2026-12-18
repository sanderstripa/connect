package updates

import (
	"context"
	"errors"
	"sync"
)

// AppUpdateProgress is the UI state of a single update. Ready means the
// platform preparation callback has completed, not merely that the archive
// was downloaded.
type AppUpdateProgress struct {
	Phase      string `json:"phase"`
	Version    string `json:"version,omitempty"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Error      string `json:"error,omitempty"`
}

// AppUpdateJob prevents overlapping app update/rollback operations. Platform
// callbacks must implement the privileged transaction and live browser
// coordination; neither downloading nor staging alone grants restart.
type AppUpdateJob struct {
	mu       sync.Mutex
	progress AppUpdateProgress
	restart  func() error
}

func (j *AppUpdateJob) Status() AppUpdateProgress {
	j.mu.Lock()
	defer j.mu.Unlock()
	p := j.progress
	if p.Phase == "" {
		p.Phase = "available"
	}
	return p
}

func (j *AppUpdateJob) Prepare(ctx context.Context, version string,
	download func(context.Context, string, func(int64, int64)) (*AppPackage, error),
	prepare func(context.Context, *AppPackage) (func() error, error)) error {
	if appVersionPattern.FindStringSubmatch(version) == nil || download == nil || prepare == nil {
		return errors.New("invalid application update job")
	}
	j.mu.Lock()
	if j.progress.Phase != "" && j.progress.Phase != "available" && j.progress.Phase != "failed" {
		j.mu.Unlock()
		return errors.New("application update already in progress")
	}
	j.restart = nil
	j.progress = AppUpdateProgress{Phase: "downloading", Version: version}
	j.mu.Unlock()
	fail := func(err error) error {
		j.mu.Lock()
		j.progress.Phase = "failed"
		j.progress.Error = err.Error()
		j.restart = nil
		j.mu.Unlock()
		return err
	}
	p, err := download(ctx, version, func(done, total int64) {
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.progress.Phase == "downloading" && done >= j.progress.Downloaded && total >= done && total > 0 {
			j.progress.Downloaded = done
			j.progress.Total = total
		}
	})
	if err != nil {
		return fail(err)
	}
	if p == nil || appVersionPattern.FindStringSubmatch(p.Version) == nil || appVersionPattern.FindStringSubmatch(p.Version)[1] != appVersionPattern.FindStringSubmatch(version)[1] {
		return fail(errors.New("download prepared the wrong application version"))
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	j.mu.Lock()
	j.progress.Phase = "installing"
	j.mu.Unlock()
	launch, err := prepare(ctx, p)
	if err != nil {
		return fail(err)
	}
	if launch == nil {
		return fail(errors.New("application restart has not been prepared"))
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	j.mu.Lock()
	j.restart = launch
	j.progress.Phase = "ready"
	j.mu.Unlock()
	return nil
}

func (j *AppUpdateJob) Restart() error {
	j.mu.Lock()
	if j.progress.Phase != "ready" || j.restart == nil {
		j.mu.Unlock()
		return errors.New("application update is not ready")
	}
	launch := j.restart
	j.progress.Phase = "restarting"
	j.mu.Unlock()
	if err := launch(); err != nil {
		j.mu.Lock()
		// Keep the prepared transaction for retry; its launcher is responsible
		// for rolling back any failed launch before returning.
		j.progress.Phase = "ready"
		j.progress.Error = err.Error()
		j.mu.Unlock()
		return err
	}
	return nil
}
