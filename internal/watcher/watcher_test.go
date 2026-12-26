package watcher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatchDetectsNestedSubtreeWriteAndCancelsCleanly(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls atomic.Int32
	triggered := make(chan struct{}, 4)

	errCh := make(chan error, 1)
	go func() {
		errCh <- Watch(ctx, root, 80*time.Millisecond, func() {
			calls.Add(1)
			select {
			case triggered <- struct{}{}:
			default:
			}
		})
	}()

	// Give the watcher a brief moment to register its kernel handle.
	time.Sleep(100 * time.Millisecond)

	// Create a brand-new nested <FlowGUID>/<Hash>/pData subtree, matching PAD behavior.
	nestedDir := filepath.Join(root, "new-flow-guid", "ABCD1234")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedDir, "pData"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-triggered:
	case <-time.After(3 * time.Second):
		t.Fatalf("watcher did not trigger after nested file write")
	}

	if calls.Load() < 1 {
		t.Fatalf("expected at least 1 callback, got %d", calls.Load())
	}

	// Cancel context and verify Watch exits promptly.
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Watch returned unexpected error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Watch did not exit promptly after context cancellation")
	}
}

func TestWatchMultiHandlesMultipleRootsAndCleanCancel(t *testing.T) {
	base := t.TempDir()
	root1 := filepath.Join(base, "Workspace")
	root2 := filepath.Join(base, "PADDebuggerTemp")
	if err := os.MkdirAll(root1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root2, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	triggered := make(chan struct{}, 4)
	errCh := make(chan error, 1)
	go func() {
		errCh <- WatchMulti(ctx, []string{root1, root2, filepath.Join(base, "NotYetCreated")}, 80*time.Millisecond, func() {
			select {
			case triggered <- struct{}{}:
			default:
			}
		})
	}()

	time.Sleep(120 * time.Millisecond)

	flowDir := filepath.Join(root2, "8b40169b-3af6-f111-a2d0-00224808f707")
	if err := os.MkdirAll(flowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "script.robin"), []byte("SET X TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-triggered:
	case <-time.After(3 * time.Second):
		t.Fatalf("WatchMulti did not trigger after write inside second root")
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("WatchMulti returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("WatchMulti did not exit promptly after cancel")
	}
}

func TestWatchMultiKeepsReportingChanges(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	changes := make(chan struct{}, 10)
	go func() { _ = WatchMulti(ctx, []string{root}, 60*time.Millisecond, func() { changes <- struct{}{} }) }()
	time.Sleep(150 * time.Millisecond)

	for i := range 3 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d", i)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		select {
		case <-changes:
		case <-time.After(3 * time.Second):
			t.Fatalf("change %d was not reported", i+1)
		}
	}
}
