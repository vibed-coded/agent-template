package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	manifestRelPath       = ".gantry/manifest.json"
	legacyManifestRelPath = ".agent-template/manifest.json"
	manifestSchema        = 1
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
	dir := filepath.Dir(path)
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("manifest directory %s must be a real directory (not a symlink)", dir)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect manifest directory %s: %w", dir, err)
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("manifest path %s must be a regular file (not a symlink or directory)", path)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect manifest %s: %w", path, err)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create manifest directory: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data, 0o644)
}

func writeFileAtomic(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".gantry-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file %s: %w", tmpPath, err)
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return fmt.Errorf("chmod temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("install %s: %w", path, err)
	}
	cleanup = false
	return nil
}

type manifestDrift struct {
	Exists   bool     `json:"exists"`
	Path     string   `json:"path"`
	Legacy   bool     `json:"legacy,omitempty"`
	Modified []string `json:"modified,omitempty"`
	Missing  []string `json:"missing,omitempty"`
	Error    string   `json:"error,omitempty"`
}

func resolveManifestReadPath(projectDir string) (string, bool) {
	primary := filepath.Join(projectDir, filepath.FromSlash(manifestRelPath))
	if _, err := os.Lstat(primary); err == nil || !os.IsNotExist(err) {
		return primary, false
	}
	legacy := filepath.Join(projectDir, filepath.FromSlash(legacyManifestRelPath))
	if _, err := os.Lstat(legacy); err == nil || !os.IsNotExist(err) {
		return legacy, true
	}
	return primary, false
}

func inspectManifestDrift(projectDir string) manifestDrift {
	mPath, isLegacy := resolveManifestReadPath(projectDir)
	drift := manifestDrift{Path: mPath, Legacy: isLegacy}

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
		return filepath.Join(xdgState, "gantry", "templates-manifest.json")
	}
	// Never leak into real $HOME/.local/state when config path was explicitly isolated.
	if isolated {
		return ""
	}
	home := a.Getenv("HOME")
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "state", "gantry", "templates-manifest.json")
}

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
