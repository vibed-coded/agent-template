package cli

import (
	"encoding/json"
	"fmt"
	"strings"
)

type hcStatus struct {
	Available bool            `json:"available"`
	Terminals json.RawMessage `json:"terminals,omitempty"`
	Table     string          `json:"table,omitempty"`
	Note      string          `json:"note,omitempty"`
}

type statusResult struct {
	OK         bool            `json:"ok"`
	ProjectDir string          `json:"project_dir"`
	Main       mainStatus      `json:"main"`
	Worktrees  []worktreeEntry `json:"worktrees"`
	HC         hcStatus        `json:"hc"`
}

func (a *App) runStatus(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "dir", takesValue: true},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		fmt.Fprint(a.Stdout, `Usage: agent-template status [--dir <project-dir>] [--json]

Show main/ health (clean + detached HEAD), active git worktrees, and live hc terminals.
`)
		return 0
	}
	if len(pos) > 0 {
		return a.fail(jsonOut, "status takes no positional arguments")
	}

	if _, err := a.lookPath("git"); err != nil {
		return a.fail(jsonOut, "git not found on PATH; install Git and retry")
	}
	projectDir, err := a.resolveDir(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}

	mc := a.checkMainClean(projectDir)
	if !mc.OK {
		return a.fail(jsonOut, mc.Error)
	}
	wts, err := a.listWorktrees(projectDir)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}

	hc := hcStatus{}
	if _, err := a.lookPath("hc"); err != nil {
		hc.Note = "(hc not on PATH)"
	} else if jsonOut {
		if out, err := a.runCmd(projectDir, "hc", "ls", "--all", "--json"); err == nil && json.Valid([]byte(out.Stdout)) {
			hc.Available = true
			hc.Terminals = json.RawMessage(strings.TrimSpace(out.Stdout))
		} else {
			hc.Note = "(hc not running)"
		}
	} else {
		if out, err := a.runCmd(projectDir, "hc", "ls", "--table"); err == nil {
			hc.Available = true
			hc.Table = strings.TrimRight(out.Stdout, "\n")
		} else {
			hc.Note = "(hc not running)"
		}
	}

	res := statusResult{
		OK:         true,
		ProjectDir: projectDir,
		Main:       mc,
		Worktrees:  wts,
		HC:         hc,
	}
	if jsonOut {
		return a.writeJSON(res)
	}

	fmt.Fprintf(a.Stdout, "OK: %s is clean and detached at %s.\n", mc.Path, mc.Commit)
	for _, wt := range wts {
		headShort := wt.HEAD
		if len(headShort) > 7 {
			headShort = headShort[:7]
		}
		ref := "(detached HEAD)"
		if wt.Branch != "" {
			ref = "[" + wt.Branch + "]"
		}
		fmt.Fprintf(a.Stdout, "%s  %s %s\n", wt.Path, headShort, ref)
	}
	fmt.Fprintln(a.Stdout, "--- hc terminals ---")
	if hc.Available {
		fmt.Fprintln(a.Stdout, hc.Table)
	} else {
		fmt.Fprintln(a.Stdout, hc.Note)
	}
	return 0
}
