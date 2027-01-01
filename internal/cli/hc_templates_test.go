package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	scaffold "github.com/vibed-coded/gantry"
)

func TestRenderAndParseTemplateCommand(t *testing.T) {
	base := []byte("---\nname: implementer\ndescription: Does work\ncommand: <agent-command>\n---\nBody text\n")

	for _, tc := range []struct {
		name     string
		cmd      string
		wantLine string
	}{
		{"plain", "claude", "command: claude"},
		{"with flags", "codex --no-daemon", "command: codex --no-daemon"},
		{"comma in args", "claude --allowedTools Read,Grep", `command: "claude --allowedTools Read,Grep"`},
		{"PATH wrapper", `PATH="/opt/bin:$PATH" exec pi --flag`, `command: "PATH=\"/opt/bin:$PATH\" exec pi --flag"`},
		{"colon space", "wrapper --note foo: bar", `command: "wrapper --note foo: bar"`},
		{"yaml tilde", "~", `command: "~"`},
		{"yaml true", "true", `command: "true"`},
		{"yaml TRUE", "TRUE", `command: "TRUE"`},
		{"yaml false", "false", `command: "false"`},
		{"yaml null", "null", `command: "null"`},
		{"yaml Null", "Null", `command: "Null"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rendered, err := renderTemplateCommand(base, tc.cmd)
			if err != nil {
				t.Fatalf("renderTemplateCommand(%q): %v", tc.cmd, err)
			}
			if !strings.Contains(string(rendered), tc.wantLine+"\n") {
				t.Errorf("rendered template missing %q:\n%s", tc.wantLine, string(rendered))
			}
			if !strings.Contains(string(rendered), "Body text\n") {
				t.Errorf("body altered:\n%s", string(rendered))
			}
			got, found, err := parseTemplateCommand(rendered)
			if err != nil || !found || got != tc.cmd {
				t.Fatalf("round-trip failed: got=%q found=%v err=%v", got, found, err)
			}
		})
	}

	// Single-quoted YAML value with escaped single quote.
	singleQuoted := []byte("---\nname: wiki\ndescription: Wiki\ncommand: 'my-agent --msg ''hi'''\n---\nbody\n")
	if got, found, err := parseTemplateCommand(singleQuoted); err != nil || !found || got != "my-agent --msg 'hi'" {
		t.Fatalf("single-quoted parse failed: got=%q found=%v err=%v", got, found, err)
	}

	// Error paths.
	for _, bad := range [][]byte{
		[]byte("no frontmatter\n"),
		[]byte("---\nname: x\n"),
		[]byte("---\nname: x\n---\nbody\n"),
	} {
		if _, err := renderTemplateCommand(bad, "claude"); err == nil {
			t.Errorf("expected render error for %q", string(bad))
		}
	}
	if _, found, err := parseTemplateCommand([]byte("---\nname: x\n---\nbody\n")); err != nil || found {
		t.Errorf("expected found=false err=nil, got found=%v err=%v", found, err)
	}
	if _, _, err := parseTemplateCommand([]byte("---\ncommand: \"unterminated\n---\nbody\n")); err == nil {
		t.Errorf("expected error for invalid double-quoted YAML scalar")
	}
	for _, badSingle := range [][]byte{
		[]byte("---\ncommand: 'unterminated\n---\nbody\n"),
		[]byte("---\ncommand: 'it's'\n---\nbody\n"),
		[]byte("---\ncommand: 'odd'''quotes'\n---\nbody\n"),
		[]byte("---\ncommand: 'trailing''\n---\nbody\n"),
	} {
		if _, _, err := parseTemplateCommand(badSingle); err == nil {
			t.Errorf("expected error for invalid single-quoted YAML scalar %q", string(badSingle))
		}
	}
}

func TestParseRoleCommandFlagsAndValidation(t *testing.T) {
	parsed, err := parseRoleCommandFlags([]string{
		"implementer=codex --no-daemon",
		"reviewer=claude --allowedTools Read,Grep",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if parsed["implementer"] != "codex --no-daemon" || parsed["reviewer"] != "claude --allowedTools Read,Grep" {
		t.Fatalf("unexpected parsed map: %+v", parsed)
	}

	for _, bad := range [][]string{
		{"implementer"},
		{"unknown=claude"},
		{"implementer=   "},
		{"implementer=line1\nline2"},
		{"implementer=claude", "implementer=pi"},
	} {
		if _, err := parseRoleCommandFlags(bad); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
	for _, bad := range []string{
		"  ",
		"\nclaude",
		"claude\n",
		"\rclaude",
		"claude\r",
		"a\rb",
		"claude\x00",
		"claude\x07",
		"claude\x1b[31m",
		"claude\x7f",
		"claude\u2028next",
		"claude\u2029next",
	} {
		if _, err := validateTemplateCommand(bad); err == nil {
			t.Errorf("expected validateTemplateCommand error for %q", bad)
		}
	}
}

func TestParseCommandLine(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		wantExe  string
		wantArgs []string
		wantPath string
		hasPath  bool
	}{
		{"claude", "claude", nil, "", false},
		{"codex --no-daemon", "codex", []string{"--no-daemon"}, "", false},
		{`PATH="/opt/bin:$PATH" exec pi --model test`, "pi", []string{"--model", "test"}, "/opt/bin:$PATH", true},
		{`FOO=bar /usr/local/bin/my-agent --arg 'a b'`, "/usr/local/bin/my-agent", []string{"--arg", "a b"}, "", false},
		{`"/path with spaces/agent" --flag`, "/path with spaces/agent", []string{"--flag"}, "", false},
		{`FOO=bar`, "", nil, "", false},
	} {
		got, err := parseCommandLine(tc.raw)
		if err != nil {
			t.Fatalf("parseCommandLine(%q): %v", tc.raw, err)
		}
		if got.Executable != tc.wantExe || got.HasPATH != tc.hasPath || got.InlinePATH != tc.wantPath || strings.Join(got.Args, "|") != strings.Join(tc.wantArgs, "|") {
			t.Errorf("parseCommandLine(%q) = %+v, want exe=%q args=%v path=%q hasPath=%v", tc.raw, got, tc.wantExe, tc.wantArgs, tc.wantPath, tc.hasPath)
		}
	}
	for _, bad := range []string{`claude "unclosed`, `claude \`} {
		if _, err := parseCommandLine(bad); err == nil {
			t.Errorf("expected parse error for %q", bad)
		}
	}
}

func TestHCInstallCustomAndPerRoleCommands(t *testing.T) {
	h := newHarness(t)
	tplDir := filepath.Join(h.xdgConfig, "herdr-core", "templates")

	// Reject invalid command / role-command inputs cleanly.
	for _, args := range [][]string{
		{"hc", "install", "--command", "  ", "--json"},
		{"hc", "install", "--role-command", "bogus=claude", "--json"},
		{"hc", "install", "--role-command", "missing-equals", "--json"},
		{"hc", "install", "--role-command", "reviewer=claude", "--role-command", "reviewer=pi", "--json"},
	} {
		code, out, _ := h.run(h.root, args...)
		if code == 0 {
			t.Fatalf("expected failure for %v, got output: %s", args, out)
		}
		readJSON[errorEnvelope](t, out)
	}

	// Default + per-role overrides including commas (must not split on comma).
	code, out, errOut := h.run(
		h.root,
		"hc", "install",
		"--command", "claude",
		"--role-command", "implementer=codex --no-daemon",
		"--role-command", "reviewer=claude --allowedTools Read,Grep",
		"--json",
	)
	if code != 0 {
		t.Fatalf("hc install failed (%d): out=%s err=%s", code, out, errOut)
	}
	res := readJSON[hcInstallResult](t, out)
	if !res.OK || len(res.Files) != len(scaffold.HerdrTemplates) {
		t.Fatalf("unexpected install result: %+v", res)
	}
	wantCmds := map[string]string{
		"implementer": "codex --no-daemon",
		"reviewer":    "claude --allowedTools Read,Grep",
		"supervisor":  "claude",
		"wiki":        "claude",
	}
	for role, want := range wantCmds {
		if res.Commands[role] != want {
			t.Errorf("Commands[%s] = %q, want %q", role, res.Commands[role], want)
		}
		data, err := os.ReadFile(filepath.Join(tplDir, role+".md"))
		if err != nil {
			t.Fatalf("read installed %s.md: %v", role, err)
		}
		got, found, err := parseTemplateCommand(data)
		if err != nil || !found || got != want {
			t.Errorf("installed %s.md command = %q (found=%v err=%v), want %q", role, got, found, err, want)
		}
	}

	// Re-running with identical flags is unchanged.
	code, out, errOut = h.run(
		h.root,
		"hc", "install",
		"--command", "claude",
		"--role-command", "implementer=codex --no-daemon",
		"--role-command", "reviewer=claude --allowedTools Read,Grep",
		"--json",
	)
	if code != 0 {
		t.Fatalf("idempotent hc install failed (%d): %s %s", code, out, errOut)
	}
	for _, f := range readJSON[hcInstallResult](t, out).Files {
		if f.Status != "unchanged" {
			t.Errorf("expected unchanged for %s, got %s", f.Path, f.Status)
		}
	}

	// Switching command without --force refuses to overwrite installed templates.
	code, out, _ = h.run(h.root, "hc", "install", "--command", "my-other-agent", "--json")
	if code == 0 {
		t.Fatalf("expected conflict when switching command without --force")
	}
	conflict := readJSON[hcInstallResult](t, out)
	if len(conflict.Conflicts) != len(scaffold.HerdrTemplates) {
		t.Fatalf("expected %d conflicts, got %+v", len(scaffold.HerdrTemplates), conflict.Conflicts)
	}

	// With --force, updates all templates and records new hashes in templates-manifest.json.
	code, out, errOut = h.run(h.root, "hc", "install", "--command", "my-other-agent", "--force", "--json")
	if code != 0 {
		t.Fatalf("hc install --force failed (%d): %s %s", code, out, errOut)
	}
	forced := readJSON[hcInstallResult](t, out)
	m, err := loadManifest(forced.StateManifestPath)
	if err != nil {
		t.Fatalf("load templates manifest: %v", err)
	}
	for _, f := range forced.Files {
		if f.Status != "overwritten" {
			t.Errorf("expected overwritten for %s, got %s", f.Path, f.Status)
		}
		disk, err := os.ReadFile(filepath.Join(tplDir, f.Path))
		if err != nil {
			t.Fatal(err)
		}
		if m.Files[f.Path].SHA256 != sha256Hex(disk) {
			t.Errorf("manifest SHA256 mismatch for %s", f.Path)
		}
	}

	// Human output does not prescribe pi and reports placeholder action when unconfigured.
	code, out, errOut = h.run(h.root, "hc", "install", "--force")
	if code != 0 {
		t.Fatalf("human hc install --force failed (%d): %s %s", code, out, errOut)
	}
	if strings.Contains(out, "plain pi is not a supervisor") {
		t.Errorf("hc install output still contains pi-prescriptive wording:\n%s", out)
	}
	if !strings.Contains(out, "Action required") || !strings.Contains(out, placeholderTemplateCommand) {
		t.Errorf("hc install output missing placeholder action notice:\n%s", out)
	}
}

func TestDoctorValidatesConfiguredAgentCommands(t *testing.T) {
	writeFakeBin := func(dir, name string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	findCheck := func(res doctorResult, name string) (doctorCheck, bool) {
		for _, c := range res.Checks {
			if c.Name == name {
				return c, true
			}
		}
		return doctorCheck{}, false
	}

	t.Run("configured non-pi commands pass", func(t *testing.T) {
		h := newHarness(t)
		h.installMockHCAndGH(filepath.Join(h.root, "mock.json"), filepath.Join(h.root, "mock.log"))
		customDir := filepath.Join(h.root, "custom-agents")
		if err := os.MkdirAll(customDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFakeBin(h.binDir, "claude")
		writeFakeBin(h.binDir, "codex")
		absAgent := writeFakeBin(customDir, "abs-agent")
		writeFakeBin(customDir, "wrapped-agent")

		code, out, errOut := h.run(
			h.root,
			"hc", "install",
			"--command", "claude",
			"--role-command", "implementer=codex --no-daemon",
			"--role-command", "reviewer="+absAgent+" --read-only",
			"--role-command", `wiki=PATH="`+customDir+`:$PATH" exec wrapped-agent`,
			"--json",
		)
		if code != 0 {
			t.Fatalf("hc install failed (%d): %s %s", code, out, errOut)
		}
		code, out, errOut = h.run(h.root, "doctor", "--json")
		if code != 0 {
			t.Fatalf("doctor failed (%d): %s %s", code, out, errOut)
		}
		chk, ok := findCheck(readJSON[doctorResult](t, out), "herdr:commands")
		if !ok || chk.Status != "ok" {
			t.Fatalf("expected herdr:commands ok, got found=%v check=%+v", ok, chk)
		}
	})

	t.Run("placeholder warns without failing", func(t *testing.T) {
		h := newHarness(t)
		h.installMockHCAndGH(filepath.Join(h.root, "mock.json"), filepath.Join(h.root, "mock.log"))
		if code, _, errOut := h.run(h.root, "hc", "install", "--json"); code != 0 {
			t.Fatalf("hc install failed: %s", errOut)
		}
		code, out, _ := h.run(h.root, "doctor", "--json")
		if code != 0 {
			t.Fatalf("expected doctor exit 0 on warn, got %d: %s", code, out)
		}
		chk, ok := findCheck(readJSON[doctorResult](t, out), "herdr:commands")
		if !ok || chk.Status != "warn" || !strings.Contains(chk.Detail, placeholderTemplateCommand) {
			t.Fatalf("expected placeholder warn, got found=%v check=%+v", ok, chk)
		}
	})

	t.Run("missing configured command fails", func(t *testing.T) {
		h := newHarness(t)
		h.installMockHCAndGH(filepath.Join(h.root, "mock.json"), filepath.Join(h.root, "mock.log"))
		if code, _, errOut := h.run(h.root, "hc", "install", "--command", "definitely-missing-agent", "--json"); code != 0 {
			t.Fatalf("hc install failed: %s", errOut)
		}
		code, out, _ := h.run(h.root, "doctor", "--json")
		if code == 0 {
			t.Fatalf("expected doctor failure for missing agent command: %s", out)
		}
		chk, ok := findCheck(readJSON[doctorResult](t, out), "herdr:commands")
		if !ok || chk.Status != "fail" || !strings.Contains(chk.Detail, "definitely-missing-agent") {
			t.Fatalf("expected missing command fail, got found=%v check=%+v", ok, chk)
		}
	})

	t.Run("codex without no-daemon warns", func(t *testing.T) {
		h := newHarness(t)
		h.installMockHCAndGH(filepath.Join(h.root, "mock.json"), filepath.Join(h.root, "mock.log"))
		writeFakeBin(h.binDir, "codex")
		if code, _, errOut := h.run(h.root, "hc", "install", "--command", "codex", "--json"); code != 0 {
			t.Fatalf("hc install failed: %s", errOut)
		}
		code, out, _ := h.run(h.root, "doctor", "--json")
		if code != 0 {
			t.Fatalf("expected doctor exit 0 for codex warning, got %d: %s", code, out)
		}
		chk, ok := findCheck(readJSON[doctorResult](t, out), "herdr:commands")
		if !ok || chk.Status != "warn" || !strings.Contains(chk.Detail, "missing --no-daemon") {
			t.Fatalf("expected codex --no-daemon warning, got found=%v check=%+v", ok, chk)
		}
	})

	t.Run("inline PATH missing warns", func(t *testing.T) {
		h := newHarness(t)
		h.installMockHCAndGH(filepath.Join(h.root, "mock.json"), filepath.Join(h.root, "mock.log"))
		if code, _, errOut := h.run(h.root, "hc", "install", "--command", `PATH="/nonexistent/dir" exec ghost-agent`, "--json"); code != 0 {
			t.Fatalf("hc install failed: %s", errOut)
		}
		code, out, _ := h.run(h.root, "doctor", "--json")
		if code != 0 {
			t.Fatalf("expected doctor exit 0 for inline PATH warn, got %d: %s", code, out)
		}
		chk, ok := findCheck(readJSON[doctorResult](t, out), "herdr:commands")
		if !ok || chk.Status != "warn" || !strings.Contains(chk.Detail, "inline PATH") {
			t.Fatalf("expected inline PATH warning, got found=%v check=%+v", ok, chk)
		}
	})

	t.Run("non-executable absolute path fails", func(t *testing.T) {
		h := newHarness(t)
		h.installMockHCAndGH(filepath.Join(h.root, "mock.json"), filepath.Join(h.root, "mock.log"))
		nonExec := filepath.Join(h.root, "not-exec")
		if err := os.WriteFile(nonExec, []byte("plain"), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, _, errOut := h.run(h.root, "hc", "install", "--command", nonExec, "--json"); code != 0 {
			t.Fatalf("hc install failed: %s", errOut)
		}
		code, out, _ := h.run(h.root, "doctor", "--json")
		if code == 0 {
			t.Fatalf("expected doctor fail for non-executable path: %s", out)
		}
		chk, ok := findCheck(readJSON[doctorResult](t, out), "herdr:commands")
		if !ok || chk.Status != "fail" || !strings.Contains(chk.Detail, "not executable") {
			t.Fatalf("expected not executable fail, got found=%v check=%+v", ok, chk)
		}
	})
}
