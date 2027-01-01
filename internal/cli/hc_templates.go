package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	scaffold "github.com/vibed-coded/gantry"
)

const placeholderTemplateCommand = "<agent-command>"

// validTemplateRoles returns the role names derived from scaffold.HerdrTemplates.
func validTemplateRoles() map[string]bool {
	roles := make(map[string]bool, len(scaffold.HerdrTemplates))
	for _, spec := range scaffold.HerdrTemplates {
		roles[strings.TrimSuffix(path.Base(spec.Path), ".md")] = true
	}
	return roles
}

// sortedTemplateRoles returns the known template role names in sorted order.
func sortedTemplateRoles() []string {
	roleMap := validTemplateRoles()
	roles := make([]string, 0, len(roleMap))
	for r := range roleMap {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	return roles
}

// validateTemplateCommand checks that a configured agent command is non-empty,
// single-line, and free of control characters or Unicode line/paragraph separators.
func validateTemplateCommand(cmd string) (string, error) {
	for _, r := range cmd {
		if r == '\r' || r == '\n' || r == '\u2028' || r == '\u2029' || unicode.IsControl(r) {
			return "", fmt.Errorf("agent command must be a single line without control characters")
		}
	}
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return "", fmt.Errorf("agent command must not be empty")
	}
	return trimmed, nil
}

// parseRoleCommandFlags parses repeatable --role-command <role=cmd> entries.
func parseRoleCommandFlags(entries []string) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	valid := validTemplateRoles()
	out := make(map[string]string, len(entries))
	for _, raw := range entries {
		role, cmdRaw, ok := strings.Cut(raw, "=")
		if !ok {
			return nil, fmt.Errorf("invalid --role-command %q (expected <role=command>)", raw)
		}
		role = strings.TrimSpace(role)
		if !valid[role] {
			return nil, fmt.Errorf("unknown role %q in --role-command (expected one of: %s)", role, strings.Join(sortedTemplateRoles(), ", "))
		}
		if _, dup := out[role]; dup {
			return nil, fmt.Errorf("duplicate --role-command for role %q", role)
		}
		cmd, err := validateTemplateCommand(cmdRaw)
		if err != nil {
			return nil, fmt.Errorf("invalid command for role %q: %w", role, err)
		}
		out[role] = cmd
	}
	return out, nil
}

// formatYAMLCommand formats a command value as a YAML scalar, quoting when needed
// so special characters (quotes, commas, colons, hashes, etc.) round-trip cleanly.
func formatYAMLCommand(cmd string) string {
	if needsYAMLQuote(cmd) {
		return strconv.Quote(cmd)
	}
	return cmd
}

func needsYAMLQuote(s string) bool {
	if s == "" {
		return true
	}
	// Quote YAML null and boolean plain scalars so they stay strings.
	switch strings.ToLower(s) {
	case "~", "true", "false", "null":
		return true
	}
	if s[0] == ' ' || s[len(s)-1] == ' ' || s[len(s)-1] == ':' {
		return true
	}
	// Leading YAML indicator characters (excluding '<' which is valid in YAML 1.2 plain scalars
	// and used by the unconfigured placeholder).
	switch s[0] {
	case '-', '?', ':', ',', '[', ']', '{', '}', '#', '&', '*', '!', '|', '>', '\'', '"', '%', '@', '`':
		return true
	}
	if strings.Contains(s, ": ") || strings.Contains(s, " #") {
		return true
	}
	for _, r := range s {
		switch r {
		case '"', '\'', '\\', '[', ']', '{', '}', ',', '\t':
			return true
		}
		if !unicode.IsPrint(r) {
			return true
		}
	}
	return false
}

// splitFrontmatter splits a Markdown template into (frontmatter, body, err).
func splitFrontmatter(content []byte) (string, string, error) {
	text := string(content)
	if !strings.HasPrefix(text, "---\n") {
		return "", "", fmt.Errorf("missing YAML frontmatter start")
	}
	parts := strings.SplitN(text[4:], "\n---\n", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("missing YAML frontmatter terminator")
	}
	return parts[0], parts[1], nil
}

// renderTemplateCommand replaces the frontmatter command: line while leaving all
// other frontmatter keys and template body unchanged.
func renderTemplateCommand(content []byte, command string) ([]byte, error) {
	fm, body, err := splitFrontmatter(content)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(fm, "\n")
	replaced := false
	for i, line := range lines {
		if strings.HasPrefix(line, "command:") {
			lines[i] = "command: " + formatYAMLCommand(command)
			replaced = true
			break
		}
	}
	if !replaced {
		return nil, fmt.Errorf("frontmatter missing command field")
	}
	return []byte("---\n" + strings.Join(lines, "\n") + "\n---\n" + body), nil
}

// parseTemplateCommand reads and unquotes the command: field from template frontmatter.
func parseTemplateCommand(content []byte) (string, bool, error) {
	fm, _, err := splitFrontmatter(content)
	if err != nil {
		return "", false, err
	}
	for _, line := range strings.Split(fm, "\n") {
		if !strings.HasPrefix(line, "command:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "command:"))
		unquoted, err := unquoteYAMLValue(raw)
		if err != nil {
			return "", true, fmt.Errorf("invalid command scalar %q: %w", raw, err)
		}
		return strings.TrimSpace(unquoted), true, nil
	}
	return "", false, nil
}

func unquoteYAMLValue(raw string) (string, error) {
	if len(raw) > 0 && raw[0] == '"' {
		if len(raw) < 2 || raw[len(raw)-1] != '"' {
			return "", fmt.Errorf("unterminated double-quoted string")
		}
		return strconv.Unquote(raw)
	}
	if len(raw) > 0 && raw[0] == '\'' {
		if len(raw) < 2 || raw[len(raw)-1] != '\'' {
			return "", fmt.Errorf("unterminated single-quoted string")
		}
		inner := raw[1 : len(raw)-1]
		var b strings.Builder
		b.Grow(len(inner))
		for i := 0; i < len(inner); i++ {
			if inner[i] != '\'' {
				b.WriteByte(inner[i])
				continue
			}
			if i+1 >= len(inner) || inner[i+1] != '\'' {
				return "", fmt.Errorf("unescaped single quote in single-quoted string")
			}
			b.WriteByte('\'')
			i++
		}
		return b.String(), nil
	}
	return raw, nil
}

type parsedCommand struct {
	Executable string
	Args       []string
	InlinePATH string
	HasPATH    bool
}

// parseCommandLine tokenizes a single-line shell command using POSIX-style quoting,
// skipping leading KEY=VALUE environment assignments and an optional leading `exec`.
func parseCommandLine(raw string) (parsedCommand, error) {
	tokens, err := splitShellTokens(raw)
	if err != nil {
		return parsedCommand{}, err
	}
	var pc parsedCommand
	i := 0
	for i < len(tokens) {
		k, v, ok := strings.Cut(tokens[i], "=")
		if !ok || !isEnvName(k) {
			break
		}
		if k == "PATH" {
			pc.InlinePATH = v
			pc.HasPATH = true
		}
		i++
	}
	if i < len(tokens) && tokens[i] == "exec" {
		i++
	}
	if i >= len(tokens) {
		return pc, nil
	}
	pc.Executable = tokens[i]
	if i+1 < len(tokens) {
		pc.Args = tokens[i+1:]
	}
	return pc, nil
}

func isEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 && !unicode.IsLetter(r) && r != '_' {
			return false
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

func splitShellTokens(s string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	quote := rune(0)
	escaped := false

	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			inToken = true
			escaped = false
			continue
		}
		if quote == '\'' {
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
				inToken = true
			}
			continue
		}
		if quote == '"' {
			if r == '"' {
				quote = 0
			} else if r == '\\' {
				escaped = true
			} else {
				cur.WriteRune(r)
				inToken = true
			}
			continue
		}
		switch r {
		case '\\':
			escaped = true
			inToken = true
		case '\'', '"':
			quote = r
			inToken = true
		case ' ', '\t':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if escaped {
		return nil, fmt.Errorf("trailing escape in command")
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote in command")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func lookPathIn(exe, pathEnv string) (string, error) {
	if pathEnv == "" {
		return "", fmt.Errorf("%s not found on PATH", exe)
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, exe)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		if info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s not found on PATH", exe)
}

func expandInlinePATH(inline, currentPATH string) string {
	return os.Expand(inline, func(key string) string {
		if key == "PATH" {
			return currentPATH
		}
		return ""
	})
}

func isExecutablePath(exe string) (string, error) {
	info, err := os.Stat(exe)
	if err != nil {
		return "", fmt.Errorf("%s not found", exe)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", exe)
	}
	if info.Mode()&0o111 == 0 {
		return "", fmt.Errorf("%s is not executable", exe)
	}
	return exe, nil
}

func hasArg(args []string, target string) bool {
	for _, a := range args {
		if a == target {
			return true
		}
	}
	return false
}
