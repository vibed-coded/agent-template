package cli

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var supervisorNamePattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

type supervisorResult struct {
	OK         bool   `json:"ok"`
	ProjectDir string `json:"project_dir"`
	Address    string `json:"address,omitempty"`
	Error      string `json:"error,omitempty"`
}

func (a *App) runSupervisor(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(a.Stdout, `Usage: agent-template supervisor launch [--dir <project-dir>] [--name <name>] [--json] <goal>

Launch the installed Herdr supervisor template in the workspace root, with a
non-empty initial goal. The terminal survives its parent; use hc attach to view it.
The terminal name defaults to 'supervisor' and must be 1-32 characters (a-z, 0-9, '-' or '_').
Install templates explicitly with 'agent-template hc install' first.
`)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "launch" {
		return a.fail(false, fmt.Sprintf("unknown supervisor subcommand %q (expected: launch)", args[0]))
	}
	return a.runSupervisorLaunch(args[1:])
}

func (a *App) runSupervisorLaunch(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "dir", takesValue: true},
		{name: "name", takesValue: true},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		return a.runSupervisor([]string{"--help"})
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return a.fail(jsonOut, "supervisor launch requires one non-empty goal argument")
	}
	name := "supervisor"
	if value, ok := flags["name"]; ok {
		if !supervisorNamePattern.MatchString(value) {
			return a.fail(jsonOut, "--name must be 1-32 characters (a-z, 0-9, '-' or '_')")
		}
		name = value
	}
	projectDir, err := a.resolveDir(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if _, err := a.lookPath("git"); err != nil {
		return a.fail(jsonOut, "git not found on PATH; install Git and retry")
	}
	if main := a.checkMainClean(projectDir); !main.OK {
		return a.fail(jsonOut, main.Error)
	}
	if _, err := a.lookPath("hc"); err != nil {
		return a.fail(jsonOut, "hc not found on PATH; install Herdr Core and retry")
	}

	// Verify Herdr itself can see the role; a missing template could otherwise
	// be interpreted as a program named "supervisor" rather than the role.
	templates, err := a.runCmd(projectDir, "hc", "templates", "--json")
	if err != nil {
		return a.fail(jsonOut, fmt.Sprintf("cannot list Herdr templates: %s", strings.TrimSpace(templates.Stderr)))
	}
	var listing struct {
		Templates []struct {
			Name string `json:"name"`
		} `json:"templates"`
	}
	if err := json.Unmarshal([]byte(templates.Stdout), &listing); err != nil {
		return a.fail(jsonOut, "cannot parse Herdr template listing")
	}
	found := false
	for _, template := range listing.Templates {
		if template.Name == "supervisor" {
			found = true
			break
		}
	}
	if !found {
		return a.fail(jsonOut, "Herdr supervisor template not found; run `agent-template hc install` and check `hc templates`")
	}

	// Keep even a name beginning with '-' bound to the option, not a separate flag.
	out, err := a.runCmd(projectDir, "hc", "run", "--json", "--bg", "--outlive-parent", "--name="+name, "--cwd", projectDir, "--", "supervisor", pos[0])
	result := supervisorResult{ProjectDir: projectDir}
	var launch struct {
		Address      string `json:"address"`
		Template     string `json:"template"`
		FirstMessage *struct {
			Sent   bool   `json:"sent"`
			Reason string `json:"reason"`
		} `json:"first_message"`
	}
	decodeErr := json.Unmarshal([]byte(out.Stdout), &launch)
	result.Address = launch.Address
	switch {
	case err != nil:
		result.Error = fmt.Sprintf("hc run failed: %s; a terminal may have been created; inspect `hc ls --all` before retrying", strings.TrimSpace(out.Stderr))
	case decodeErr != nil || launch.Address == "":
		result.Error = "cannot verify hc run result; a terminal may have been created; inspect `hc ls --all` before retrying"
	case launch.Template != "supervisor":
		result.Error = "hc did not report the supervisor template; inspect this terminal before retrying"
	case launch.FirstMessage == nil || !launch.FirstMessage.Sent:
		result.Error = "the initial goal was not confirmed delivered; inspect this terminal and resolve readiness before sending or retrying"
		if launch.FirstMessage != nil && launch.FirstMessage.Reason != "" {
			result.Error += ": " + launch.FirstMessage.Reason
		}
	default:
		result.OK = true
	}
	if jsonOut {
		if a.writeJSON(result) != 0 {
			return 1
		}
	} else if !result.OK {
		if result.Address != "" {
			fmt.Fprintf(a.Stderr, "Terminal: %s\n", result.Address)
		}
		fmt.Fprintf(a.Stderr, "ERROR: %s\n", result.Error)
	} else {
		fmt.Fprintf(a.Stdout, "Started supervisor %s in %s. Attach with: hc attach %s\n", result.Address, projectDir, result.Address)
	}
	if !result.OK {
		return 1
	}
	return 0
}
