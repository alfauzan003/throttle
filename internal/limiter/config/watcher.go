package config

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type Watcher struct {
	path     string
	debounce time.Duration
}

func NewWatcher(path string, debounce time.Duration) *Watcher {
	if debounce <= 0 {
		debounce = 150 * time.Millisecond
	}
	return &Watcher{path: path, debounce: debounce}
}

func (w *Watcher) Run(ctx context.Context, onLoad func(*Config) error, onError func(error)) error {
	cfg, err := Load(w.path)
	if err != nil {
		return err
	}
	if err := onLoad(cfg); err != nil {
		return err
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("new watcher: %w", err)
	}
	defer fsw.Close()

	dir := filepath.Dir(w.path)
	if err := fsw.Add(dir); err != nil {
		return fmt.Errorf("watch config dir: %w", err)
	}

	var (
		timerMu sync.Mutex
		timer   *time.Timer
	)

	reload := func() {
		cfg, err := Load(w.path)
		if err != nil {
			if onError != nil {
				onError(err)
			}
			return
		}
		if err := onLoad(cfg); err != nil && onError != nil {
			onError(err)
		}
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-fsw.Errors:
			if err != nil {
				return fmt.Errorf("watch error: %w", err)
			}
		case event := <-fsw.Events:
			if filepath.Clean(event.Name) != filepath.Clean(w.path) {
				continue
			}
			if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
				continue
			}
			timerMu.Lock()
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(w.debounce, reload)
			timerMu.Unlock()
		}
	}
}
