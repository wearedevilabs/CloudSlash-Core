// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package policy

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/fsnotify/fsnotify"
	"gopkg.in/yaml.v3"
)

// PolicyDoc represents the YAML structure of a policy file.
type PolicyDoc struct {
	Rules []DynamicRule `yaml:"rules"`
}

// Loader manages hot-reloading of CEL policies from a directory.
type Loader struct {
	Engine  *CELEngine
	dir     string
	logger  *slog.Logger
	onError func(msg string)
}

// NewLoader initializes the file-system watcher for sovereign cloud policies.
func NewLoader(e *CELEngine, dir string, logger *slog.Logger, onError func(msg string)) *Loader {
	if logger == nil {
		logger = slog.Default()
	}
	if onError == nil {
		onError = func(msg string) { logger.Error("Policy load error", "details", msg) }
	}
	return &Loader{
		Engine:  e,
		dir:     dir,
		logger:  logger,
		onError: onError,
	}
}

// Start begins watching the policy directory.
func (l *Loader) Start(ctx context.Context) error {
	if err := os.MkdirAll(l.dir, 0755); err != nil {
		return fmt.Errorf("failed to create policy dir: %w", err)
	}

	// Initial load
	if err := l.reloadAll(); err != nil {
		l.onError(fmt.Sprintf("Initial policy compilation failed: %v", err))
	} else {
		l.logger.Info("Sovereign Cloud SDK: Initial policies loaded successfully", "dir", l.dir)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("failed to init fsnotify: %w", err)
	}

	if err := watcher.Add(l.dir); err != nil {
		watcher.Close()
		return fmt.Errorf("failed to watch policy dir: %w", err)
	}

	go func() {
		defer watcher.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				// We care about writes, creates, and removes to yaml files
				if strings.HasSuffix(event.Name, ".yaml") || strings.HasSuffix(event.Name, ".yml") {
					if event.Op&fsnotify.Write == fsnotify.Write || event.Op&fsnotify.Create == fsnotify.Create || event.Op&fsnotify.Remove == fsnotify.Remove {
						l.logger.Info("Policy file modification detected, triggering hot-reload", "file", event.Name)
						if err := l.reloadAll(); err != nil {
							l.onError(fmt.Sprintf("Sovereign Cloud syntax error - hot-reload rejected: %v", err))
						} else {
							l.logger.Info("Sovereign Cloud SDK hot-reloaded successfully")
						}
					}
				}
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				l.logger.Warn("fsnotify error", "error", err)
			}
		}
	}()

	return nil
}

// reloadAll reads all YAML files in the directory and compiles them.
// The CEL engine RWMutex safely hot-swaps the memory map on success.
func (l *Loader) reloadAll() error {
	var allRules []DynamicRule

	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return fmt.Errorf("failed to read policy directory: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".yaml") && !strings.HasSuffix(entry.Name(), ".yml") {
			continue
		}

		path := filepath.Join(l.dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", entry.Name(), err)
		}

		var doc PolicyDoc
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("YAML unmarshal syntax error in %s: %w", entry.Name(), err)
		}

		allRules = append(allRules, doc.Rules...)
	}

	// This is thread-safe; the engine locks, wipes, and compiles.
	if err := l.Engine.Compile(allRules); err != nil {
		return err
	}

	return nil
}

// ActivePolicies returns a snapshot of currently active rules from the engine.
func (l *Loader) ActivePolicies() []DynamicRule {
	l.Engine.Mu.RLock()
	defer l.Engine.Mu.RUnlock()

	out := make([]DynamicRule, 0, len(l.Engine.rules))
	for _, r := range l.Engine.rules {
		out = append(out, r)
	}
	return out
}
