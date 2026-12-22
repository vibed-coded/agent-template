package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	manifestRelPath = ".agent-template/manifest.json"
	manifestSchema  = 1
)

// Manifest records scaffold provenance and per-file SHA-256 checksums for future upgrade safety.
type Manifest struct {
	SchemaVersion   int                      `json:"schema_version"`
	ScaffoldVersion string                   `json:"scaffold_version"`
	InstalledAt     string                   `json:"installed_at"`
	RepoURL         string                   `json:"repo_url,omitempty"`
	Files           map[string]ManifestEntry `json:"files"`
}

// ManifestEntry tracks a single installed file's checksum, permissions, and ownership status.
type ManifestEntry struct {
	SHA256 string `json:"sha256"`
	Mode   string `json:"mode"`
	Status string `json:"status"` // "managed" or "user_owned"
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func loadManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	if m.Files == nil {
		m.Files = make(map[string]ManifestEntry)
	}
	return &m, nil
}

func writeManifest(path string, m *Manifest) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create manifest directory: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write manifest %s: %w", path, err)
	}
	return nil
}

type manifestDrift struct {
	Exists   bool     `json:"exists"`
	Path     string   `json:"path"`
	Modified []string `json:"modified,omitempty"`
	Missing  []string `json:"missing,omitempty"`
	Error    string   `json:"error,omitempty"`
}

func inspectManifestDrift(projectDir string) manifestDrift {
	mPath := filepath.Join(projectDir, filepath.FromSlash(manifestRelPath))
	drift := manifestDrift{Path: mPath}

	m, err := loadManifest(mPath)
	if err != nil {
		if os.IsNotExist(err) {
			return drift
		}
		drift.Exists = true
		drift.Error = err.Error()
		return drift
	}
	drift.Exists = true

	for rel, entry := range m.Files {
		if entry.Status != "managed" {
			continue
		}
		full := filepath.Join(projectDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			if os.IsNotExist(err) {
				drift.Missing = append(drift.Missing, rel)
			} else {
				drift.Modified = append(drift.Modified, rel)
			}
			continue
		}
		if sha256Hex(data) != entry.SHA256 {
			drift.Modified = append(drift.Modified, rel)
		}
	}
	sort.Strings(drift.Modified)
	sort.Strings(drift.Missing)
	return drift
}

func (a *App) templateStateManifestPath(isolated bool) string {
	if xdgState := a.Getenv("XDG_STATE_HOME"); xdgState != "" {
		return filepath.Join(xdgState, "agent-template", "templates-manifest.json")
	}
	// Never leak into real $HOME/.local/state when config path was explicitly isolated.
	if isolated {
		return ""
	}
	home := a.Getenv("HOME")
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "state", "agent-template", "templates-manifest.json")
}

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
