package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcherReloadsUpdatedConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yaml")
	writeRulesFile(t, path, `
rules:
  signup:
    algorithm: fixed_window
    window_seconds: 60
    max: 2
    on_redis_error: fail_open
`)

	loads := make(chan *Config, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	watcher := NewWatcher(path, 10*time.Millisecond)
	done := make(chan error, 1)
	go func() {
		done <- watcher.Run(ctx, func(cfg *Config) error {
			loads <- cfg
			return nil
		}, func(error) {})
	}()

	initial := waitForConfig(t, loads)
	if got := initial.Rules["signup"].Max; got != 2 {
		t.Fatalf("want initial max 2, got %d", got)
	}

	writeRulesFile(t, path, `
rules:
  signup:
    algorithm: fixed_window
    window_seconds: 60
    max: 7
    on_redis_error: fail_open
`)

	reloaded := waitForConfig(t, loads)
	if got := reloaded.Rules["signup"].Max; got != 7 {
		t.Fatalf("want reloaded max 7, got %d", got)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watcher returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher did not exit")
	}
}

func TestWatcherReportsInvalidReloadAndKeepsLastGoodConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yaml")
	writeRulesFile(t, path, `
rules:
  signup:
    algorithm: fixed_window
    window_seconds: 60
    max: 2
    on_redis_error: fail_open
`)

	loads := make(chan *Config, 4)
	loadErrs := make(chan error, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	watcher := NewWatcher(path, 10*time.Millisecond)
	done := make(chan error, 1)
	go func() {
		done <- watcher.Run(ctx, func(cfg *Config) error {
			loads <- cfg
			return nil
		}, func(err error) {
			loadErrs <- err
		})
	}()

	initial := waitForConfig(t, loads)
	initialVersion := initial.Version

	writeRulesFile(t, path, `
rules:
  signup:
    algorithm: fixed_window
    window_seconds: 60
    max: 0
    on_redis_error: fail_open
`)

	err := waitForError(t, loadErrs)
	if err == nil {
		t.Fatal("expected reload error")
	}

	writeRulesFile(t, path, `
rules:
  signup:
    algorithm: fixed_window
    window_seconds: 60
    max: 9
    on_redis_error: fail_open
`)

	reloaded := waitForConfig(t, loads)
	if reloaded.Version == initialVersion {
		t.Fatal("expected a new config version after valid reload")
	}
	if got := reloaded.Rules["signup"].Max; got != 9 {
		t.Fatalf("want reloaded max 9, got %d", got)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watcher returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher did not exit")
	}
}

func writeRulesFile(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write rules file: %v", err)
	}
}

func waitForConfig(t *testing.T, ch <-chan *Config) *Config {
	t.Helper()
	select {
	case cfg := <-ch:
		return cfg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for config reload")
		return nil
	}
}

func waitForError(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reload error")
		return nil
	}
}

func TestWatcherPropagatesInitialLoadFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yaml")
	writeRulesFile(t, path, `
rules:
  signup:
    algorithm: fixed_window
    window_seconds: 60
    max: 0
    on_redis_error: fail_open
`)

	watcher := NewWatcher(path, 10*time.Millisecond)
	err := watcher.Run(context.Background(), func(*Config) error { return nil }, func(error) {})
	if err == nil {
		t.Fatal("expected initial load failure")
	}
	if !errors.Is(err, context.Canceled) && err.Error() == "" {
		t.Fatal("expected non-empty initial load error")
	}
}
