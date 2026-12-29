// Command coverreport measures changed, executable Go lines from a Go coverage profile.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type block struct {
	startLine, startCol, endLine, endCol, hits int
}

type summary struct {
	MergeBaseSHA string   `json:"merge_base_sha"`
	HeadSHA      string   `json:"head_sha"`
	Dirty        bool     `json:"dirty"`
	Covered      int      `json:"changed_lines_covered"`
	Total        int      `json:"changed_lines_total"`
	Percent      *float64 `json:"changed_lines_percent"`
}

func git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

func readProfile(path, module string) (map[string][]block, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	result := make(map[string][]block)
	profileLine := regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$`)
	s := bufio.NewScanner(f)
	if !s.Scan() || !strings.HasPrefix(s.Text(), "mode: ") {
		return nil, errors.New("invalid coverage profile header")
	}
	for s.Scan() {
		m := profileLine.FindStringSubmatch(s.Text())
		if m == nil {
			return nil, fmt.Errorf("invalid coverage profile line: %s", s.Text())
		}
		if !strings.HasPrefix(m[1], module+"/") {
			return nil, fmt.Errorf("unexpected coverage profile package: %s", m[1])
		}
		v := make([]int, 5)
		for i := range v {
			v[i], err = strconv.Atoi(m[i+2])
			if err != nil {
				return nil, err
			}
		}
		name := strings.TrimPrefix(m[1], module+"/")
		result[name] = append(result[name], block{v[0], v[1], v[2], v[3], v[4]})
	}
	return result, s.Err()
}

func changedLines(diff string) (map[int]bool, error) {
	changed := make(map[int]bool)
	hunkLine := regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)
	line := 0
	inHunk := false
	for _, text := range strings.Split(diff, "\n") {
		if strings.HasPrefix(text, "@@ ") {
			m := hunkLine.FindStringSubmatch(text)
			if m == nil {
				return nil, fmt.Errorf("invalid diff hunk: %s", text)
			}
			var err error
			line, err = strconv.Atoi(m[1])
			if err != nil {
				return nil, err
			}
			inHunk = true
			continue
		}
		if !inHunk || text == "" {
			continue
		}
		switch text[0] {
		case '+':
			changed[line] = true
			line++
		case ' ':
			line++
		case '-', '\\':
		default:
			return nil, fmt.Errorf("unexpected diff line: %s", text)
		}
	}
	return changed, nil
}

func inside(b block, p token.Position) bool {
	return (p.Line > b.startLine || p.Line == b.startLine && p.Column >= b.startCol) &&
		(p.Line < b.endLine || p.Line == b.endLine && p.Column < b.endCol)
}

func checkInitExpr(fset *token.FileSet, path string, expr ast.Expr, changed map[int]bool) error {
	switch e := expr.(type) {
	case *ast.BasicLit, *ast.Ident, *ast.FuncLit:
		return nil
	case *ast.SelectorExpr:
		return checkInitExpr(fset, path, e.X, changed)
	case *ast.ParenExpr:
		return checkInitExpr(fset, path, e.X, changed)
	case *ast.UnaryExpr:
		if e.Op != token.ARROW {
			return checkInitExpr(fset, path, e.X, changed)
		}
	case *ast.BinaryExpr:
		if err := checkInitExpr(fset, path, e.X, changed); err != nil {
			return err
		}
		return checkInitExpr(fset, path, e.Y, changed)
	case *ast.KeyValueExpr:
		if err := checkInitExpr(fset, path, e.Key, changed); err != nil {
			return err
		}
		return checkInitExpr(fset, path, e.Value, changed)
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			if err := checkInitExpr(fset, path, elt, changed); err != nil {
				return err
			}
		}
		return nil
	}
	for line := fset.Position(expr.Pos()).Line; line <= fset.Position(expr.End()).Line; line++ {
		if changed[line] {
			return fmt.Errorf("Go coverage cannot measure changed package initializer %s:%d", path, line)
		}
	}
	return nil
}

func parseModule(mod string) (string, error) {
	for _, line := range strings.Split(mod, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return fields[1], nil
		}
		break
	}
	return "", errors.New("invalid go.mod module declaration")
}

// measured returns executable token lines and whether any block on that line was hit.
// Braces and punctuation alone are not executable; comments are ignored by Scanner.
func measured(path string, src []byte, blocks []block, changed map[int]bool) (map[int]bool, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		return nil, err
	}
	// Go coverage does not instrument non-literal package variable initializers.
	// Fail rather than report a misleading pass when such an expression was changed.
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			value := spec.(*ast.ValueSpec)
			for _, expr := range value.Values {
				if err := checkInitExpr(fset, path, expr, changed); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(blocks) == 0 {
		functions := false
		ast.Inspect(file, func(n ast.Node) bool {
			switch fn := n.(type) {
			case *ast.FuncDecl:
				functions = functions || fn.Body != nil && len(fn.Body.List) > 0
			case *ast.FuncLit:
				functions = functions || len(fn.Body.List) > 0
			}
			return true
		})
		if functions {
			return nil, fmt.Errorf("no coverage data for executable Go file %s", path)
		}
		return map[int]bool{}, nil
	}
	fileSet := token.NewFileSet()
	tf := fileSet.AddFile(path, -1, len(src))
	var scan scanner.Scanner
	scan.Init(tf, src, nil, 0)
	lines := make(map[int]bool)
	for {
		pos, tok, _ := scan.Scan()
		if tok == token.EOF {
			break
		}
		switch tok {
		case token.LBRACE, token.RBRACE, token.LPAREN, token.RPAREN, token.LBRACK, token.RBRACK, token.SEMICOLON, token.COMMA, token.COLON:
			continue
		}
		p := fileSet.Position(pos)
		for _, b := range blocks {
			if inside(b, p) {
				lines[p.Line] = lines[p.Line] || b.hits > 0
			}
		}
	}
	return lines, nil
}

func report(base, profile, out string) error {
	merge, err := git("merge-base", base, "HEAD")
	if err != nil {
		return err
	}
	merge = strings.TrimSpace(merge)
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	status, err := git("status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return err
	}
	modBytes, err := os.ReadFile("go.mod")
	if err != nil {
		return err
	}
	module, err := parseModule(string(modBytes))
	if err != nil {
		return err
	}
	blocks, err := readProfile(profile, module)
	if err != nil {
		return err
	}
	files, err := git("diff", "--no-ext-diff", "--no-renames", "--name-only", "-z", merge, "--", "*.go")
	if err != nil {
		return err
	}
	type uncoveredLine struct {
		path string
		line int
	}
	var uncovered []uncoveredLine
	s := summary{MergeBaseSHA: merge, HeadSHA: strings.TrimSpace(head), Dirty: status != ""}
	for _, path := range strings.Split(files, "\x00") {
		if path == "" || strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		diff, err := git("diff", "--no-ext-diff", "--no-color", "--no-renames", "--unified=0", merge, "--", path)
		if err != nil {
			return err
		}
		changed, err := changedLines(diff)
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			continue
		}
		lines, err := measured(path, src, blocks[path], changed)
		if err != nil {
			return err
		}
		for line, hit := range lines {
			if !changed[line] {
				continue
			}
			s.Total++
			if hit {
				s.Covered++
			} else {
				uncovered = append(uncovered, uncoveredLine{path: path, line: line})
			}
		}
	}
	if s.Total > 0 {
		p := 100 * float64(s.Covered) / float64(s.Total)
		s.Percent = &p
	}
	sort.Slice(uncovered, func(i, j int) bool {
		if uncovered[i].path != uncovered[j].path {
			return uncovered[i].path < uncovered[j].path
		}
		return uncovered[i].line < uncovered[j].line
	})
	var uncoveredText []string
	for _, u := range uncovered {
		uncoveredText = append(uncoveredText, fmt.Sprintf("%s:%d", u.path, u.line))
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	text := fmt.Sprintf("Changed executable Go lines: %d/%d covered\n", s.Covered, s.Total)
	text += "Excluded: Go test files (tests are not production code); non-Go files are not measured.\n"
	if len(uncoveredText) > 0 {
		text += "Uncovered:\n" + strings.Join(uncoveredText, "\n") + "\n"
	}
	if err := os.WriteFile(filepath.Join(out, "diff.txt"), []byte(text), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "summary.json"), append(data, '\n'), 0o644)
}

func main() {
	base := flag.String("base", "origin/main", "PR base ref")
	profile := flag.String("profile", "coverage/cover.out", "Go coverage profile")
	out := flag.String("out", "coverage", "output directory")
	flag.Parse()
	if err := report(*base, *profile, *out); err != nil {
		fmt.Fprintln(os.Stderr, "coverage:", err)
		os.Exit(1)
	}
}
