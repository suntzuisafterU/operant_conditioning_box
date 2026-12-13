// Package commands exposes the task/script manifest advertised by
// GET /commands. The manifest is generated at request time by running
// src/list_commands.py, which introspects main_box_control.py's argparse
// definitions so it always reflects the live code.
package commands

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
)

// Flag describes a single argparse flag.
type Flag struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Choices     []string `json:"choices,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Task describes a top-level task accepted by POST /run.
type Task struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Flags       []Flag `json:"flags"`
}

// Script describes a Python script accepted by POST /script.
type Script struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Manifest is the full response body for GET /commands.
type Manifest struct {
	Version string   `json:"version"`
	Tasks   []Task   `json:"tasks"`
	Scripts []Script `json:"scripts"`
}

// Load runs src/list_commands.py and returns the live manifest.
func Load(srcRoot string) (Manifest, error) {
	if srcRoot == "" {
		return Manifest{}, fmt.Errorf("srcRoot not configured: cannot determine available commands")
	}
	scriptPath := filepath.Join(srcRoot, "list_commands.py")
	out, err := exec.Command("python3", scriptPath).Output()
	if err != nil {
		return Manifest{}, fmt.Errorf("run list_commands.py: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(out, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse list_commands.py output: %w", err)
	}
	return m, nil
}
