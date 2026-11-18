// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"io"
	"log"
	"log/slog"

	"github.com/hashicorp/go-hclog"
)

type slogAdapter struct {
	l    *slog.Logger
	name string
	args []interface{}
}

// Verify satisfaction
var _ hclog.Logger = (*slogAdapter)(nil)

func (s *slogAdapter) Log(level hclog.Level, msg string, args ...interface{}) {
	var slogLevel slog.Level
	switch level {
	case hclog.Trace:
		slogLevel = slog.LevelDebug - 4
	case hclog.Debug:
		slogLevel = slog.LevelDebug
	case hclog.Info:
		slogLevel = slog.LevelInfo
	case hclog.Warn:
		slogLevel = slog.LevelWarn
	case hclog.Error:
		slogLevel = slog.LevelError
	default:
		slogLevel = slog.LevelInfo
	}

	// Slog attributes
	// hclog args are key-value pairs (mostly).
	// slog args are also key-value pairs.
	// We should just pass them through.
	// But we need to prepend s.args

	allArgs := append([]interface{}{}, s.args...)
	allArgs = append(allArgs, args...)

	s.l.Log(context.Background(), slogLevel, msg, allArgs...)
}

func (s *slogAdapter) Trace(msg string, args ...interface{}) { s.Log(hclog.Trace, msg, args...) }
func (s *slogAdapter) Debug(msg string, args ...interface{}) { s.Log(hclog.Debug, msg, args...) }
func (s *slogAdapter) Info(msg string, args ...interface{})  { s.Log(hclog.Info, msg, args...) }
func (s *slogAdapter) Warn(msg string, args ...interface{})  { s.Log(hclog.Warn, msg, args...) }
func (s *slogAdapter) Error(msg string, args ...interface{}) { s.Log(hclog.Error, msg, args...) }

func (s *slogAdapter) IsTrace() bool { return true }
func (s *slogAdapter) IsDebug() bool { return true }
func (s *slogAdapter) IsInfo() bool  { return true }
func (s *slogAdapter) IsWarn() bool  { return true }
func (s *slogAdapter) IsError() bool { return true }

func (s *slogAdapter) With(args ...interface{}) hclog.Logger {
	newArgs := append([]interface{}{}, s.args...)
	newArgs = append(newArgs, args...)
	return &slogAdapter{l: s.l, name: s.name, args: newArgs}
}

func (s *slogAdapter) Named(name string) hclog.Logger {
	newName := s.name
	if newName != "" {
		newName += "." + name
	} else {
		newName = name
	}
	// We can use slog sub-logger? or just track name?
	// hclog usually prefixes name.
	// slog doesn't have a concept of name unless added as attr.
	return &slogAdapter{l: s.l.With("logger", newName), name: newName, args: s.args}
}

func (s *slogAdapter) ResetNamed(name string) hclog.Logger {
	return &slogAdapter{l: s.l.With("logger", name), name: name, args: s.args}
}

func (s *slogAdapter) SetLevel(level hclog.Level) {
	// No-op, slog level managed externally
}

func (s *slogAdapter) StandardLogger(opts *hclog.StandardLoggerOptions) *log.Logger {
	return log.New(io.Discard, "", 0)
}

func (s *slogAdapter) StandardWriter(opts *hclog.StandardLoggerOptions) io.Writer {
	return io.Discard
}

func (s *slogAdapter) ImpliedArgs() []interface{} {
	return s.args
}

func (s *slogAdapter) GetLevel() hclog.Level {
	return hclog.Info
}

func (s *slogAdapter) Name() string {
	return s.name
}
