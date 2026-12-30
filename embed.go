package scaffold

import (
	"embed"
	"io/fs"
)

// Assets embeds the canonical scaffold files from the repository root where
// possible, and workspace-only overrides from scaffold/.
//
//go:embed scaffold/AGENTS.md scaffold/.gitignore docs/COVERAGE.md
//go:embed scripts/check-baseline.sh scripts/check-main-clean.sh scripts/project-init.sh scripts/wt-clean.sh scripts/wt-new.sh scripts/wt-terminals.py
//go:embed hc/templates/implementer.md hc/templates/reviewer.md hc/templates/supervisor.md hc/templates/wiki.md
var Assets embed.FS

// SkillDoc embeds the canonical agent manual printed by `gantry --skill`.
//
//go:embed SKILL.md
var SkillDoc string

// FileSpec describes an embedded asset and its target file mode.
type FileSpec struct {
	Path   string
	Source string // Optional embedded source path when different from Path.
	Mode   fs.FileMode
}

// SourcePath returns the embedded asset path for this file.
func (f FileSpec) SourcePath() string {
	if f.Source != "" {
		return f.Source
	}
	return f.Path
}

// ProjectFiles lists the scaffold files installed into an initialized project workspace root.
var ProjectFiles = []FileSpec{
	{Path: "AGENTS.md", Source: "scaffold/AGENTS.md", Mode: 0o644},
	{Path: ".gitignore", Source: "scaffold/.gitignore", Mode: 0o644},
	{Path: "docs/COVERAGE.md", Mode: 0o644},
	{Path: "scripts/check-baseline.sh", Mode: 0o755},
	{Path: "scripts/check-main-clean.sh", Mode: 0o755},
	{Path: "scripts/project-init.sh", Mode: 0o755},
	{Path: "scripts/wt-clean.sh", Mode: 0o755},
	{Path: "scripts/wt-new.sh", Mode: 0o755},
	{Path: "scripts/wt-terminals.py", Mode: 0o644},
}

// HerdrTemplates lists the Herdr role templates installed explicitly via `hc install`.
var HerdrTemplates = []FileSpec{
	{Path: "hc/templates/implementer.md", Mode: 0o644},
	{Path: "hc/templates/reviewer.md", Mode: 0o644},
	{Path: "hc/templates/supervisor.md", Mode: 0o644},
	{Path: "hc/templates/wiki.md", Mode: 0o644},
}
