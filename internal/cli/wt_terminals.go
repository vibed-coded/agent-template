package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	wtDiscoveryName = regexp.MustCompile(`^([a-z][a-z0-9]*)-([1-9][0-9]*)-([a-z0-9]+(?:-[a-z0-9]+)*)$`)
	wtLocalAddress  = regexp.MustCompile(`^t[0-9a-z]+$`)
)

type wtTerminal struct {
	Address string            `json:"address"`
	Parent  string            `json:"parent"`
	CWD     string            `json:"cwd"`
	State   string            `json:"state"`
	Labels  map[string]string `json:"labels"`
}

type wtTerminalScope struct {
	projectDir, path, owner, issue, branch string
}

func (a *App) wtTerminalScope(projectDir, name, path string) (wtTerminalScope, error) {
	match := wtDiscoveryName.FindStringSubmatch(name)
	if match == nil {
		return wtTerminalScope{}, fmt.Errorf("discovery requires a name like feat-123-example; use explicit terminal names otherwise")
	}
	owner := a.Getenv("HC_TERMINAL_ID")
	if !wtLocalAddress.MatchString(owner) {
		return wtTerminalScope{}, fmt.Errorf("HC_TERMINAL_ID must identify the local supervisor; use explicit terminal names otherwise")
	}
	return wtTerminalScope{projectDir: projectDir, path: path, owner: owner,
		issue: match[2], branch: match[1] + "/" + match[2] + "-" + match[3]}, nil
}

func (a *App) readWTJSON(dir string, value any, tool string, args ...string) error {
	out, err := a.runCmd(dir, tool, args...)
	action := "read " + tool + " " + strings.Join(args, " ")
	if err != nil {
		return commandFailure(action, out, err)
	}
	if err := json.Unmarshal([]byte(out.Stdout), value); err != nil {
		return fmt.Errorf("%s: invalid JSON response: %w", action, err)
	}
	return nil
}

func (s wtTerminalScope) list(a *App, filters ...string) ([]wtTerminal, error) {
	var result struct {
		Terminals []wtTerminal `json:"terminals"`
	}
	args := append([]string{"ls", "--all", "--json"}, filters...)
	if err := a.readWTJSON(s.projectDir, &result, "hc", args...); err != nil {
		return nil, err
	}
	if result.Terminals == nil {
		return nil, fmt.Errorf("unexpected hc ls response: missing terminals array")
	}
	for _, term := range result.Terminals {
		if !wtLocalAddress.MatchString(term.Address) {
			return nil, fmt.Errorf("unexpected non-local terminal address %q", term.Address)
		}
	}
	return result.Terminals, nil
}

func (s wtTerminalScope) get(a *App, address string) (wtTerminal, error) {
	var term wtTerminal
	if err := a.readWTJSON(s.projectDir, &term, "hc", "get", "--json", address); err != nil {
		return wtTerminal{}, err
	}
	if term.Address != address {
		return wtTerminal{}, fmt.Errorf("unexpected hc get response for %s", address)
	}
	return term, nil
}

func (s wtTerminalScope) validChild(term wtTerminal) bool {
	role := term.Labels["role"]
	return term.Labels["owner"] == s.owner && term.Labels["issue"] == s.issue &&
		(role == "implementer" || role == "reviewer") && term.Parent == s.owner &&
		term.CWD == s.path && (term.State == "live" || term.State == "finished")
}

func (s wtTerminalScope) discover(a *App) ([]wtTerminal, error) {
	// Filtered ls catches claims with mismatched cwd/parent. Unfiltered ls catches
	// missing labels and conflicting claims that the filters would hide.
	claimed, err := s.list(a, "--label", "owner="+s.owner, "--label", "issue="+s.issue)
	if err != nil {
		return nil, err
	}
	all, err := s.list(a)
	if err != nil {
		return nil, err
	}
	addresses := make(map[string]bool) // true if the filtered list claimed the address
	for _, term := range all {
		if filepath.Clean(term.CWD) == s.path || term.Parent == s.owner {
			addresses[term.Address] = false
		}
	}
	for _, term := range claimed {
		addresses[term.Address] = true
	}
	ordered := make([]string, 0, len(addresses))
	for address := range addresses {
		ordered = append(ordered, address)
	}
	sort.Strings(ordered)

	var matches []wtTerminal
	for _, address := range ordered {
		term, err := s.get(a, address)
		if err != nil {
			return nil, err
		}
		if term.Labels == nil {
			return nil, fmt.Errorf("missing labels for %s; resolve ownership manually", address)
		}
		if s.validChild(term) {
			matches = append(matches, term)
			continue
		}
		// Leave other supervisors' explicitly owned terminals alone, but abort
		// rather than assign ownership when evidence overlaps our scope.
		inPath := filepath.Clean(term.CWD) == s.path
		ourOwner := term.Labels["owner"] == s.owner
		ourIssue := term.Labels["issue"] == s.issue
		ourParent := term.Parent == s.owner
		if addresses[address] || (ourOwner && (ourIssue || inPath)) ||
			(ourParent && (ourIssue || inPath)) || (inPath && ourIssue && term.Labels["owner"] == "") {
			return nil, fmt.Errorf("ambiguous ownership or metadata for %s; inspect with hc get", address)
		}
	}
	return matches, nil
}

func (s wtTerminalScope) retire(a *App, candidates []wtTerminal, output io.Writer) error {
	for _, term := range candidates {
		address := term.Address
		current, err := s.get(a, address)
		if err != nil {
			return err
		}
		if !s.validChild(current) {
			return fmt.Errorf("%s changed since discovery; no further cleanup performed", address)
		}
		fmt.Fprintf(output, "Stopping hc terminal: %s\n", address)
		if current.State == "live" {
			if out, err := a.runCmd(s.projectDir, "hc", "kill", address); err != nil {
				// It may have exited between get and kill, but still needs to be ours.
				current, getErr := s.get(a, address)
				if getErr != nil || current.State != "finished" || !s.validChild(current) {
					return commandFailure("hc kill "+address, out, err)
				}
			}
		}
		if out, err := a.runCmd(s.projectDir, "hc", "rm", address); err != nil {
			return commandFailure("hc rm "+address, out, err)
		}
	}
	return nil
}

type wtPullRequest struct {
	HeadRefName       *string `json:"headRefName"`
	IsCrossRepository *bool   `json:"isCrossRepository"`
	State             *string `json:"state"`
	Number            *int    `json:"number"`
	URL               *string `json:"url"`
}

func (a *App) wtClosedPRReason(mainDir, branch string) (string, error) {
	var prs []wtPullRequest
	if err := a.readWTJSON(mainDir, &prs, "gh", "pr", "list", "--head", branch, "--state", "all",
		"--limit", "1000", "--json", "headRefName,isCrossRepository,state,number,url"); err != nil {
		return "", err
	}
	if prs == nil {
		return "", fmt.Errorf("unexpected gh pr list response: missing PR array")
	}
	var reason string
	var open bool
	for _, pr := range prs {
		if pr.HeadRefName == nil || pr.IsCrossRepository == nil || pr.State == nil || pr.Number == nil || pr.URL == nil {
			return "", fmt.Errorf("unexpected pull request entry")
		}
		if *pr.HeadRefName != branch || *pr.IsCrossRepository {
			continue
		}
		switch *pr.State {
		case "OPEN":
			open = true
		case "CLOSED", "MERGED":
			if reason == "" {
				reason = fmt.Sprintf("PR #%d %s %s", *pr.Number, strings.ToLower(*pr.State), *pr.URL)
			}
		default:
			return "", fmt.Errorf("unexpected pull request state %q", *pr.State)
		}
	}
	if open {
		return "", nil
	}
	return reason, nil
}

func (a *App) staleWTTerminals(mainDir, branch string, candidates []wtTerminal) ([]staleCandidate, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	prReason, err := a.wtClosedPRReason(mainDir, branch)
	if err != nil {
		return nil, err
	}
	var stale []staleCandidate
	for _, term := range candidates {
		var reasons []string
		if term.State == "finished" {
			reasons = append(reasons, "finished")
		}
		if prReason != "" {
			reasons = append(reasons, prReason)
		}
		if len(reasons) != 0 {
			stale = append(stale, staleCandidate{Address: term.Address, Role: term.Labels["role"],
				State: term.State, Reason: strings.Join(reasons, "; ")})
		}
	}
	return stale, nil
}
