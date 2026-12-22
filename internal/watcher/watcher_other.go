//go:build !windows

package watcher

import (
	"context"
	"io/fs"
	"path/filepath"
	"time"
)

// Watch provides a portable polling fallback on non-Windows systems.
func Watch(ctx context.Context, root string, debounce time.Duration, onChange func()) error {
	if debounce <= 0 {
		debounce = 400 * time.Millisecond
	}
	prev := snapshotMtimes(root)
	ticker := time.NewTicker(debounce)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			cur := snapshotMtimes(root)
			if !mapsEqual(prev, cur) {
				prev = cur
				onChange()
			}
		}
	}
}

func snapshotMtimes(root string) map[string]int64 {
	m := make(map[string]int64)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			m[path] = info.ModTime().UnixNano()
		}
		return nil
	})
	return m
}

func mapsEqual(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}
