package main

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
)

const defaultPort = 8787

type Config struct {
	Port int    `json:"port"`
	Key  string `json:"key"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "PC Pulse", "config.json"), nil
}

func newKey() string { return rand.Text() }

func loadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	return c, err
}

func (c Config) save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(path, b, 0o600)
}
