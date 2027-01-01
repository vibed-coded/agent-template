package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	scaffold "github.com/vibed-coded/gantry"
)

type updateFileResult struct {
	Path           string `json:"path"`
	Disposition    string `json:"disposition"` // "updated", "would_update", "unchanged", "created", "would_create", "conflict", "skipped_user_owned"
	Reason         string `json:"reason,omitempty"`
	Mode           string `json:"mode"`
	PreviousSHA256 string `json:"previous_sha256,omitempty"`
	SHA256         string `json:"sha256,omitempty"`

	content  []byte
	modeBits fs.FileMode
}

type updateResult struct {
	OK                    bool               `json:"ok"`
	DryRun                bool               `json:"dry_run"`
	ProjectDir            string             `json:"project_dir"`
	ManifestPath          string             `json:"manifest_path"`
	ManifestUpdated       bool               `json:"manifest_updated"`
	PreviousVersion       string             `json:"previous_version,omitempty"`
	ScaffoldVersion       string             `json:"scaffold_version"`
	Files                 []updateFileResult `json:"files"`
	Conflicts             []string           `json:"conflicts,omitempty"`
	Remediation           string             `json:"remediation,omitempty"`
	HerdrTemplatesTouched bool               `json:"herdr_templates_touched"`
}

var protectedWorkspaceRoots = map[string]struct{}{
	"main":            {},
	"worktrees":       {},
	"wiki":            {},
	".gantry":         {},
	".agent-template": {},
}

func (a *App) runUpdate(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "dir", takesValue: true},
		{name: "dry-run", takesValue: false},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		fmt.Fprint(a.Stdout, `Usage: gantry update [--dir <project-dir>] [--dry-run] [--json]

Safely apply embedded scaffold updates to an initialized project workspace using
.gantry/manifest.json. Fast-forwards unmodified managed files and backfills
missing managed files without overwriting local edits or user-owned files.

Never touches main/, worktrees/, wiki/, removed managed files, or Herdr
templates. Fails closed when .gantry/manifest.json is absent, invalid,
unsupported, or references unsafe paths/symlinks.
`)
		return 0
	}
	if len(pos) > 0 {
		return a.fail(jsonOut, "update takes no positional arguments")
	}

	dryRun := boolFlag(flags, "dry-run")
	projectDir, err := a.resolveDir(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	info, err := os.Stat(projectDir)
	if err != nil {
		return a.fail(jsonOut, fmt.Sprintf("inspect workspace directory %s: %v", projectDir, err))
	}
	if !info.IsDir() {
		return a.fail(jsonOut, fmt.Sprintf("workspace path %s is not a directory", projectDir))
	}

	// Reject symlinks on .gantry/ and .gantry/manifest.json before reading.
	if err := ensureWorkspaceSubpathSafeFor(projectDir, ".gantry", true, "update"); err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if err := ensureWorkspaceSubpathSafeFor(projectDir, manifestRelPath, false, "update"); err != nil {
		return a.fail(jsonOut, err.Error())
	}

	manifestPath := filepath.Join(projectDir, filepath.FromSlash(manifestRelPath))
	prior, err := loadUpdateManifest(projectDir, manifestPath)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}

	specs := append([]scaffold.FileSpec(nil), scaffold.ProjectFiles...)
	sort.Slice(specs, func(i, j int) bool { return specs[i].Path < specs[j].Path })

	// Validate all target paths and symlinks before mutating any file on disk.
	for _, spec := range specs {
		if err := validateScaffoldRelPath(spec.Path); err != nil {
			return a.fail(jsonOut, err.Error())
		}
		if err := ensureWorkspaceSubpathSafeFor(projectDir, spec.Path, false, "update"); err != nil {
			return a.fail(jsonOut, err.Error())
		}
	}

	next := &Manifest{
		SchemaVersion:   prior.SchemaVersion,
		ScaffoldVersion: prior.ScaffoldVersion,
		InstalledAt:     prior.InstalledAt,
		RepoURL:         prior.RepoURL,
		Files:           make(map[string]ManifestEntry, len(prior.Files)+len(specs)),
	}
	// Preserve every existing entry verbatim, including removed managed files.
	for k, v := range prior.Files {
		next.Files[k] = v
	}

	results := make([]updateFileResult, 0, len(specs))
	var conflicts []string
	diskChanged := false
	filesChanged := false

	for _, spec := range specs {
		content, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			return a.fail(jsonOut, fmt.Sprintf("read embedded asset %s: %v", spec.Path, err))
		}
		embeddedHash := sha256Hex(content)
		embeddedMode := fmt.Sprintf("%04o", spec.Mode)
		dest := filepath.Join(projectDir, filepath.FromSlash(spec.Path))

		entry, inManifest := prior.Files[spec.Path]
		item := updateFileResult{
			Path:     spec.Path,
			Mode:     embeddedMode,
			SHA256:   embeddedHash,
			content:  content,
			modeBits: spec.Mode,
		}
		if inManifest {
			item.PreviousSHA256 = entry.SHA256
		}

		// User-owned files are never overwritten, recreated, or reclassified.
		if inManifest && entry.Status == "user_owned" {
			item.Disposition = "skipped_user_owned"
			item.Mode = entry.Mode
			item.SHA256 = ""
			if _, statErr := os.Lstat(dest); os.IsNotExist(statErr) {
				item.Reason = "user-owned file missing on disk; skipped"
			} else if statErr != nil {
				return a.fail(jsonOut, fmt.Sprintf("inspect %s: %v", dest, statErr))
			} else {
				item.Reason = "user-owned file; preserved without modification"
			}
			results = append(results, item)
			continue
		}

		diskBytes, readErr := os.ReadFile(dest)
		fileMissing := os.IsNotExist(readErr)
		if readErr != nil && !fileMissing {
			return a.fail(jsonOut, fmt.Sprintf("read %s: %v", dest, readErr))
		}

		if fileMissing {
			item.Disposition = ternary(dryRun, "would_create", "created")
			if inManifest {
				item.Reason = "missing managed file backfilled from embedded scaffold"
			} else {
				item.Reason = "new scaffold file added from embedded scaffold"
			}
			diskChanged = true
			desired := ManifestEntry{SHA256: embeddedHash, Mode: embeddedMode, Status: "managed"}
			if !inManifest || entry != desired {
				next.Files[spec.Path] = desired
				filesChanged = true
			}
			results = append(results, item)
			continue
		}

		diskHash := sha256Hex(diskBytes)
		if diskHash == embeddedHash {
			item.Disposition = "unchanged"
			desired := ManifestEntry{SHA256: embeddedHash, Mode: embeddedMode, Status: "managed"}
			if !inManifest || entry != desired {
				next.Files[spec.Path] = desired
				filesChanged = true
			}
			results = append(results, item)
			continue
		}

		if !inManifest {
			// Do not overwrite or guess ownership for an untracked local file.
			item.Disposition = "conflict"
			item.Reason = "untracked local file differs from embedded scaffold; kept local file"
			conflicts = append(conflicts, spec.Path)
			results = append(results, item)
			continue
		}

		if diskHash == entry.SHA256 {
			item.Disposition = ternary(dryRun, "would_update", "updated")
			item.Reason = "fast-forwarded unmodified managed file to embedded scaffold"
			diskChanged = true
			next.Files[spec.Path] = ManifestEntry{SHA256: embeddedHash, Mode: embeddedMode, Status: "managed"}
			filesChanged = true
			results = append(results, item)
			continue
		}

		// Preserve both the local edit and the prior managed baseline checksum.
		item.Disposition = "conflict"
		item.Reason = "local edits differ from recorded baseline and embedded scaffold; kept local file"
		conflicts = append(conflicts, spec.Path)
		results = append(results, item)
	}

	sort.Strings(conflicts)
	remediation := ""
	if len(conflicts) > 0 {
		remediation = "Review conflicting local files, merge desired scaffold changes manually, then re-run `gantry update` (or `gantry doctor` to inspect drift)."
	}

	targetVersion := ScaffoldVersion()
	if !dryRun {
		for _, item := range results {
			dest := filepath.Join(projectDir, filepath.FromSlash(item.Path))
			switch item.Disposition {
			case "created":
				if err := ensureWorkspaceSubpathSafeFor(projectDir, item.Path, false, "update"); err != nil {
					return a.fail(jsonOut, err.Error())
				}
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					return a.fail(jsonOut, fmt.Sprintf("create parent directory for %s: %v", dest, err))
				}
				if err := writeFileExclusive(dest, item.content, item.modeBits); err != nil {
					return a.fail(jsonOut, fmt.Sprintf("write %s: %v", dest, err))
				}
			case "updated":
				if err := ensureWorkspaceSubpathSafeFor(projectDir, item.Path, false, "update"); err != nil {
					return a.fail(jsonOut, err.Error())
				}
				if err := writeFileAtomic(dest, item.content, item.modeBits); err != nil {
					return a.fail(jsonOut, fmt.Sprintf("update %s: %v", dest, err))
				}
			}
		}
	}

	versionChanged := len(conflicts) == 0 && prior.ScaffoldVersion != targetVersion
	shouldWriteManifest := !dryRun && (diskChanged || filesChanged || versionChanged)
	if shouldWriteManifest {
		if len(conflicts) == 0 {
			next.ScaffoldVersion = targetVersion
		}
		next.InstalledAt = formatTimestamp(a.Now())
		if err := writeManifest(manifestPath, next); err != nil {
			return a.fail(jsonOut, err.Error())
		}
	}

	res := updateResult{
		OK:                    true,
		DryRun:                dryRun,
		ProjectDir:            projectDir,
		ManifestPath:          manifestPath,
		ManifestUpdated:       shouldWriteManifest,
		PreviousVersion:       prior.ScaffoldVersion,
		ScaffoldVersion:       targetVersion,
		Files:                 results,
		Conflicts:             conflicts,
		Remediation:           remediation,
		HerdrTemplatesTouched: false,
	}
	if jsonOut {
		return a.writeJSON(res)
	}
	a.printUpdateHuman(res)
	return 0
}

func loadUpdateManifest(projectDir, manifestPath string) (*Manifest, error) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			legacyPath := filepath.Join(projectDir, filepath.FromSlash(legacyManifestRelPath))
			if _, legacyErr := os.Lstat(legacyPath); legacyErr == nil {
				return nil, fmt.Errorf(
					"manifest %s not found; legacy %s detected but migration is not performed by `gantry update` (refusing to guess ownership)",
					manifestPath, legacyPath,
				)
			}
			return nil, fmt.Errorf(
				"manifest %s not found; `gantry update` requires an existing schema v%d manifest and will not guess ownership for pre-existing workspaces",
				manifestPath, manifestSchema,
			)
		}
		return nil, fmt.Errorf("read manifest %s: %w", manifestPath, err)
	}

	// Check schema_version before strict decoding so unsupported versions return
	// a clear schema error rather than complaining about future fields.
	var header struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", manifestPath, err)
	}
	if header.SchemaVersion == nil {
		return nil, fmt.Errorf("invalid manifest %s: missing schema_version (supported: %d)", manifestPath, manifestSchema)
	}
	if *header.SchemaVersion != manifestSchema {
		return nil, fmt.Errorf("unsupported manifest schema_version %d in %s (supported: %d)", *header.SchemaVersion, manifestPath, manifestSchema)
	}

	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", manifestPath, err)
	}
	if m.Files == nil {
		return nil, fmt.Errorf("invalid manifest %s: files must be a JSON object", manifestPath)
	}

	keys := make([]string, 0, len(m.Files))
	for k := range m.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		if err := validateScaffoldRelPath(rel); err != nil {
			return nil, fmt.Errorf("invalid manifest %s: %w", manifestPath, err)
		}
		entry := m.Files[rel]
		if entry.Status != "managed" && entry.Status != "user_owned" {
			return nil, fmt.Errorf("invalid manifest %s: entry %q has unsupported status %q (expected managed or user_owned)", manifestPath, rel, entry.Status)
		}
		if entry.Status == "managed" && entry.SHA256 == "" {
			return nil, fmt.Errorf("invalid manifest %s: managed entry %q is missing sha256 baseline checksum", manifestPath, rel)
		}
	}
	return &m, nil
}

func validateScaffoldRelPath(rel string) error {
	if rel == "" {
		return errors.New("unsafe scaffold path: path must not be empty")
	}
	if strings.ContainsRune(rel, '\x00') || strings.ContainsRune(rel, '\\') {
		return fmt.Errorf("unsafe scaffold path %q: invalid separator or NUL byte", rel)
	}
	if path.IsAbs(rel) || filepath.IsAbs(rel) {
		return fmt.Errorf("unsafe scaffold path %q: must be relative", rel)
	}
	if path.Clean(rel) != rel {
		return fmt.Errorf("unsafe scaffold path %q: must be normalized relative path", rel)
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("unsafe scaffold path %q: traversal or empty segment not allowed", rel)
		}
	}
	if _, forbidden := protectedWorkspaceRoots[parts[0]]; forbidden {
		return fmt.Errorf("unsafe scaffold path %q: path inside protected directory %s/ is not allowed", rel, parts[0])
	}
	return nil
}

func (a *App) printUpdateHuman(res updateResult) {
	if res.DryRun {
		fmt.Fprintf(a.Stdout, "DRY RUN: planned scaffold update in %s\n", res.ProjectDir)
	} else {
		fmt.Fprintf(a.Stdout, "Updated scaffold check in %s\n", res.ProjectDir)
	}

	counts := make(map[string]int)
	for _, f := range res.Files {
		counts[f.Disposition]++
		label := strings.ToUpper(f.Disposition)
		if f.Disposition == "conflict" {
			label = "CONFLICT (kept local)"
		}
		fmt.Fprintf(a.Stdout, "  %-22s %s\n", label+":", f.Path)
	}

	if res.DryRun {
		fmt.Fprintf(a.Stdout, "Summary: %d would update, %d would create, %d unchanged, %d conflict(s), %d skipped (user-owned)\n",
			counts["would_update"], counts["would_create"], counts["unchanged"], counts["conflict"], counts["skipped_user_owned"])
	} else {
		fmt.Fprintf(a.Stdout, "Summary: %d updated, %d created, %d unchanged, %d conflict(s), %d skipped (user-owned)\n",
			counts["updated"], counts["created"], counts["unchanged"], counts["conflict"], counts["skipped_user_owned"])
		if res.ManifestUpdated {
			fmt.Fprintf(a.Stdout, "Manifest updated: %s\n", res.ManifestPath)
		} else {
			fmt.Fprintf(a.Stdout, "Manifest unchanged: %s\n", res.ManifestPath)
		}
	}
	if res.Remediation != "" {
		fmt.Fprintf(a.Stdout, "Remediation: %s\n", res.Remediation)
	}
}
