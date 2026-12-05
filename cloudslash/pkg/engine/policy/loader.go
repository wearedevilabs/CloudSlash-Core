// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package policy

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
	"github.com/fsnotify/fsnotify"
	"gopkg.in/yaml.v3"
)

// PolicyDoc represents the YAML structure of a policy file.
type PolicyDoc struct {
	Version string        `yaml:"version"`
	Name    string        `yaml:"name"`
	Rules   []DynamicRule `yaml:"rules"`
}

// PolicySource groups parsed rules by their originating file path.
type PolicySource struct {
	Path  string
	Rules []DynamicRule
}

// ParseRulesBytes parses and normalizes CEL rules from YAML bytes.
func ParseRulesBytes(data []byte) ([]DynamicRule, error) {
	var doc PolicyDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid policy YAML: %w", err)
	}
	for i := range doc.Rules {
		doc.Rules[i].Normalize()
	}
	return doc.Rules, nil
}

// LoadRulesFromFile reads and parses CEL rules from a single YAML file.
func LoadRulesFromFile(path string) ([]DynamicRule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read policy file %s: %w", path, err)
	}
	return ParseRulesBytes(data)
}

// DefaultPolicyDir returns ~/.cloudslash/policies.
func DefaultPolicyDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cloudslash", "policies")
}

// DiscoverPolicyFiles returns all active policy YAML files in deterministic order:
//  1. ~/.cloudslash/policies/*.yaml / *.yml
//  2. ~/.cloudslash/policies/*/rules.yaml (installed policy packs)
//  3. ~/.cloudslash/plugins/*/rules.yaml (plugin-bundled policy packs)
//  4. Explicit --rules file (if provided)
func DiscoverPolicyFiles(explicitFile string) []string {
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		if seen[abs] {
			return
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() {
			seen[abs] = true
			paths = append(paths, abs)
		}
	}

	if home, err := os.UserHomeDir(); err == nil {
		policyDir := filepath.Join(home, ".cloudslash", "policies")
		if entries, err := os.ReadDir(policyDir); err == nil {
			for _, e := range entries {
				name := e.Name()
				if strings.HasPrefix(name, ".") {
					continue
				}
				full := filepath.Join(policyDir, name)
				if e.IsDir() {
					add(filepath.Join(full, "rules.yaml"))
					add(filepath.Join(full, "rules.yml"))
					continue
				}
				if strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml") {
					add(full)
				}
			}
		}

		// Installed policy packs / plugins carrying rules.yaml (skip .disabled packs).
		pluginsDir := filepath.Join(home, ".cloudslash", "plugins")
		if entries, err := os.ReadDir(pluginsDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				dir := filepath.Join(pluginsDir, e.Name())
				if _, disErr := os.Stat(filepath.Join(dir, ".disabled")); disErr == nil {
					continue
				}
				add(filepath.Join(dir, "rules.yaml"))
				add(filepath.Join(dir, "rules.yml"))
			}
		}
	}

	sort.Strings(paths)
	if strings.TrimSpace(explicitFile) != "" {
		add(strings.TrimSpace(explicitFile))
	}
	return paths
}

// LoadActivePolicies loads all discovered policy files and returns both per-file
// sources and the flattened, normalized rules slice.
func LoadActivePolicies(explicitFile string) ([]PolicySource, []DynamicRule, error) {
	files := DiscoverPolicyFiles(explicitFile)
	var sources []PolicySource
	var all []DynamicRule
	for _, f := range files {
		rules, err := LoadRulesFromFile(f)
		if err != nil {
			return nil, nil, err
		}
		if len(rules) == 0 {
			continue
		}
		sources = append(sources, PolicySource{Path: f, Rules: rules})
		all = append(all, rules...)
	}
	return sources, all, nil
}

// EvalContextFromNode builds a complete, provider-agnostic CEL EvaluationContext
// from any graph.Node (including gRPC plugin nodes whose properties come from JSON).
func EvalContextFromNode(node *graph.Node) EvaluationContext {
	if node == nil {
		return EvaluationContext{
			Tags:  map[string]string{},
			Props: map[string]any{},
		}
	}

	id := node.IDStr()
	kind := node.TypeStr()
	provider := node.CRN.Provider
	region := node.CRN.Region

	// Fallback CRN parsing when node.CRN struct wasn't hydrated (e.g. loaded snapshots).
	if (provider == "" || region == "") && strings.HasPrefix(id, "crn:") {
		parts := strings.Split(id, ":")
		if len(parts) >= 6 {
			if provider == "" {
				provider = parts[2]
			}
			if region == "" {
				region = parts[3]
			}
			if kind == "" {
				kind = parts[5]
			}
		}
	}

	props := make(map[string]any, len(node.Properties))
	for k, v := range node.Properties {
		props[k] = v
	}
	if provider == "" {
		if p, ok := props["provider"].(string); ok {
			provider = p
		}
	}
	if region == "" {
		if r, ok := props["region"].(string); ok {
			region = r
		}
	}
	if kind == "" {
		if t, ok := props["type"].(string); ok {
			kind = t
		}
	}

	tags := extractStringMap(props["Tags"])
	if len(tags) == 0 {
		tags = extractStringMap(props["tags"])
	}
	if tags == nil {
		tags = map[string]string{}
	}

	res := node.TypedData
	if res == nil {
		res = props
	}

	return EvaluationContext{
		ID:       id,
		Kind:     kind,
		Cost:     node.Cost,
		Tags:     tags,
		Traits:   node.Traits,
		Provider: strings.ToLower(provider),
		Region:   strings.ToLower(region),
		Props:    props,
		IsWaste:  node.IsWaste,
		Resource: res,
	}
}

func extractStringMap(raw any) map[string]string {
	switch m := raw.(type) {
	case map[string]string:
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[k] = v
		}
		return out
	case map[string]any:
		out := make(map[string]string, len(m))
		for k, v := range m {
			if v == nil {
				continue
			}
			out[k] = fmt.Sprintf("%v", v)
		}
		return out
	default:
		return nil
	}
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
