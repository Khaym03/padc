package watcher

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"
)

// WatchFunc monitors a directory recursively and invokes onChange after debouncing bursts.
type WatchFunc func(ctx context.Context, root string, debounce time.Duration, onChange func()) error

// WatchMulti monitors multiple root directories concurrently (e.g. PAD Console\Workspace and %TEMP%\PADDebuggerTemp).
// If a root directory does not exist yet (for instance after a reboot before PAD Designer opens), WatchMulti waits
// until it is created, triggers an immediate sync, and attaches the recursive watcher automatically.
// If a watched root is deleted and recreated later, it reattaches cleanly.
func WatchMulti(ctx context.Context, roots []string, debounce time.Duration, onChange func()) error {
	if debounce <= 0 {
		debounce = 400 * time.Millisecond
	}

	var unique []string
	seen := make(map[string]struct{}, len(roots))
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		key := strings.ToLower(r)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, r)
	}
	if len(unique) == 0 {
		<-ctx.Done()
		return nil
	}

	// Funnel all root notifications through a single shared debouncer so simultaneous writes
	// across Workspace and PADDebuggerTemp coalesce into one sync.
	triggerCh := make(chan struct{}, 1)
	notify := func() {
		select {
		case triggerCh <- struct{}{}:
		default:
		}
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		var timer *time.Timer
		var timerC <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()

		for {
			select {
			case <-ctx.Done():
				return
			case <-triggerCh:
				if timer == nil {
					timer = time.NewTimer(debounce)
				} else {
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(debounce)
				}
				timerC = timer.C // It was cleared when the previous change was reported.
			case <-timerC:
				timerC = nil
				if ctx.Err() == nil {
					onChange()
				}
			}
		}
	})

	for _, root := range unique {
		wg.Add(1)
		go func(dir string) {
			defer wg.Done()
			watchRootResilient(ctx, dir, min(debounce, 150*time.Millisecond), notify)
		}(root)
	}

	wg.Wait()
	return nil
}

func watchRootResilient(ctx context.Context, dir string, innerDebounce time.Duration, notify func()) {
	const pollWait = 2 * time.Second
	waitedForCreate := false

	for {
		if ctx.Err() != nil {
			return
		}

		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			waitedForCreate = true
			select {
			case <-ctx.Done():
				return
			case <-time.After(pollWait):
				continue
			}
		}

		if waitedForCreate {
			// Directory just appeared (e.g. PAD Designer opened and created PADDebuggerTemp).
			waitedForCreate = false
			notify()
		}

		// Watch blocks until ctx is canceled or the directory is removed/inaccessible.
		err = Watch(ctx, dir, innerDebounce, notify)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			// Back off briefly before retrying if PAD recreated or momentarily locked the directory.
			select {
			case <-ctx.Done():
				return
			case <-time.After(pollWait):
			}
		}
	}
}
