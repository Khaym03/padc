package desktop

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/Khaym03/padc/internal/config"
)

const (
	updateInterval  = 6 * time.Hour
	checkTimeout    = time.Minute
	downloadTimeout = 30 * time.Minute
)

// Update states shown in the title bar.
const (
	UpdateIdle        = "idle"        // Up to date, or it could not be checked in the background.
	UpdateChecking    = "checking"    // Looking for a new version.
	UpdateDownloading = "downloading" // Downloading in the background.
	UpdateReady       = "ready"       // Restarting the app installs it.
	UpdateFailed      = "failed"      // The user has to retry or download it by hand.
	UpdateDisabled    = "disabled"    // Development build.
)

// UpdateStatus is what the title bar and Settings show about updates.
type UpdateStatus struct {
	State     string `json:"state"`
	Version   string `json:"version,omitempty"` // The new version, when there is one.
	Percent   int    `json:"percent"`
	Error     string `json:"error,omitempty"`
	CheckedAt string `json:"checkedAt,omitempty"`
}

// Updater is the part of the Wails updater that is used here.
type Updater interface {
	Check(ctx context.Context) (*updater.Release, error)
	DownloadAndInstall(ctx context.Context) error
	Restart(ctx context.Context) error
}

// Updates downloads new versions in the background and waits for the user to restart.
type Updates struct {
	updater Updater
	current string
	engine  *engine

	busy   sync.Mutex // One check or download at a time.
	mu     sync.Mutex
	status UpdateStatus
}

var releaseVersion = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

// IsReleaseVersion reports whether version comes from a release tag. Other builds never update.
func IsReleaseVersion(version string) bool { return releaseVersion.MatchString(version) }

// NewUpdates prepares updates for the running version. u may be nil in development builds.
func NewUpdates(u Updater, current string) *Updates {
	up := &Updates{updater: u, current: strings.TrimPrefix(current, "v"), status: UpdateStatus{State: UpdateIdle}}
	if u == nil || !IsReleaseVersion(current) {
		up.updater = nil
		up.status.State = UpdateDisabled
	}
	return up
}

func (u *Updates) bind(e *engine) {
	u.engine = e
	if u.updater == nil {
		u.status.State = UpdateDisabled
		return
	}
	if e.preferences().UpdateAttempt == u.current {
		u.rememberAttempt("") // The last update worked.
	}
}

// Status returns the current update status.
func (u *Updates) Status() UpdateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

func (u *Updates) set(s UpdateStatus) {
	u.mu.Lock()
	s.CheckedAt = u.status.CheckedAt
	if s.State != UpdateChecking {
		if s.State != UpdateDownloading {
			s.CheckedAt = time.Now().UTC().Format(time.RFC3339)
		}
	}
	u.status = s
	u.mu.Unlock()
	u.engine.opts.Emit(EventUpdate, s)
}

// Progress reports downloaded bytes; it only notifies the UI when the percentage changes.
func (u *Updates) Progress(written, total int64) {
	if total <= 0 {
		return
	}
	percent := int(min(100, written*100/total))
	u.mu.Lock()
	if u.status.State != UpdateDownloading || u.status.Percent == percent {
		u.mu.Unlock()
		return
	}
	u.status.Percent = percent
	s := u.status
	u.mu.Unlock()
	u.engine.opts.Emit(EventUpdate, s)
}

func (u *Updates) run(ctx context.Context) {
	if u.updater == nil {
		return
	}
	t := time.NewTicker(updateInterval)
	defer t.Stop()
	for {
		u.check(ctx, false)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// check looks for a new version and downloads it. byUser reports problems that a background check
// keeps quiet, such as having no internet, and retries a version whose installation failed.
func (u *Updates) check(ctx context.Context, byUser bool) {
	if u.updater == nil || !u.busy.TryLock() {
		return
	}
	defer u.busy.Unlock()
	if u.Status().State == UpdateReady {
		return // Already downloaded; checking again would discard it.
	}

	u.set(UpdateStatus{State: UpdateChecking})
	checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	rel, err := u.updater.Check(checkCtx)
	cancel()
	switch {
	case err != nil && byUser:
		u.set(UpdateStatus{State: UpdateFailed, Error: err.Error()})
		return
	case err != nil || rel == nil:
		u.set(UpdateStatus{State: UpdateIdle})
		return
	}

	if !byUser && u.engine.preferences().UpdateAttempt == rel.Version {
		// It was installed and restarted, yet this is still the old version.
		u.set(UpdateStatus{State: UpdateFailed, Version: rel.Version, Error: "the update could not be installed"})
		return
	}

	u.set(UpdateStatus{State: UpdateDownloading, Version: rel.Version})
	dlCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	if err := u.updater.DownloadAndInstall(dlCtx); err != nil {
		if ctx.Err() == nil {
			u.set(UpdateStatus{State: UpdateFailed, Version: rel.Version, Error: err.Error()})
		}
		return
	}
	u.set(UpdateStatus{State: UpdateReady, Version: rel.Version, Percent: 100})
}

func (u *Updates) restart(ctx context.Context) error {
	s := u.Status()
	if s.State != UpdateReady {
		return updater.ErrNotReady
	}
	u.rememberAttempt(s.Version)
	if err := u.updater.Restart(ctx); err != nil {
		u.rememberAttempt("")
		u.set(UpdateStatus{State: UpdateFailed, Version: s.Version, Error: err.Error()})
		return err
	}
	return nil
}

func (u *Updates) rememberAttempt(version string) {
	// Losing this note only means one more retry, so a failed write is not worth reporting.
	_ = u.engine.updatePreferences(func(p *config.Preferences) { p.UpdateAttempt = version })
}
