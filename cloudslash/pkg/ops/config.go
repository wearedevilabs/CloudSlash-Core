// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"os"
	"path/filepath"

	"github.com/spf13/viper"
)

// ConfigAll returns all effective configuration settings, merging the
// config file, environment overrides, and bound flags.
func ConfigAll() map[string]interface{} {
	return viper.AllSettings()
}

// ConfigGet returns a single configuration value.
func ConfigGet(key string) interface{} {
	return viper.Get(key)
}

// ConfigSet persists a configuration value to the config file, creating
// the file when it does not exist yet.
func ConfigSet(key, value string) error {
	viper.Set(key, value)
	if err := viper.WriteConfig(); err == nil {
		return nil
	}
	if err := viper.SafeWriteConfig(); err == nil {
		return nil
	}

	// Last resort: create ~/.cloudslash/cloudslash.yaml and retry. This
	// matches the search paths the CLI initializes viper with.
	home, herr := os.UserHomeDir()
	if herr != nil {
		return herr
	}
	path := filepath.Join(home, ".cloudslash", "cloudslash.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if f, err := os.Create(path); err == nil {
		f.Close()
	}
	viper.SetConfigFile(path)
	return viper.WriteConfig()
}
