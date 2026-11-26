package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"relay/internal/provider"
)

// File tools are tools written as plain files: <home>/tools/<name>.json. Each one runs one program
// (no shell) with arguments that may contain {{parameter}} placeholders, in the workspace of the
// session. They are made on first start from a few examples (git, tests) so that the user, or a
// model that the user asks, can edit them and add new ones without writing Go.
//
//	{
//	  "name": "git_log",
//	  "description": "Show the last commits",
//	  "command": ["git", "log", "--oneline", "-n", "{{count}}"],
//	  "parameters": [{"name": "count", "type": "integer", "description": "How many", "default": 10}],
//	  "timeout_seconds": 30
//	}
//
// A file tool always asks the user before it runs (the question shows the exact command line);
// "always allow" remembers the choice for the session, like for every other tool.

type fileParam struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"` // string | integer | number | boolean
	Description string          `json:"description"`
	Required    bool            `json:"required"`
	Enum        []string        `json:"enum"`
	Default     json.RawMessage `json:"default"`
}

type fileToolDef struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Command     []string    `json:"command"`
	Parameters  []fileParam `json:"parameters"`
	TimeoutSec  int         `json:"timeout_seconds"`
}

var (
	reToolName  = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)
	reParamName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	rePlacehold = regexp.MustCompile(`\{\{([a-z][a-z0-9_]*)\}\}`)
)

var reservedToolNames = map[string]bool{
	"read_file": true, "list_dir": true, "grep": true, "write_file": true, "edit_file": true,
	"run_shell": true, "web_fetch": true, "propose_extension": true,
}

func (d *fileToolDef) validate() error {
	if !reToolName.MatchString(d.Name) {
		return fmt.Errorf("name %q: use 2 to 41 characters, lowercase letters, digits and _, starting with a letter", d.Name)
	}
	if reservedToolNames[d.Name] || strings.HasPrefix(d.Name, "mcp__") || strings.HasPrefix(d.Name, "team_") {
		return fmt.Errorf("name %q is used by a built-in tool", d.Name)
	}
	if strings.TrimSpace(d.Description) == "" {
		return fmt.Errorf("description is required: the model reads it to know when to use the tool")
	}
	if len(d.Command) == 0 || strings.TrimSpace(d.Command[0]) == "" {
		return fmt.Errorf("command must be a list: the program, then its arguments")
	}
	if rePlacehold.MatchString(d.Command[0]) {
		return fmt.Errorf("the program itself cannot be a parameter")
	}
	known := map[string]bool{}
	for _, p := range d.Parameters {
		if !reParamName.MatchString(p.Name) || known[p.Name] {
			return fmt.Errorf("parameter name %q is invalid or repeated", p.Name)
		}
		switch p.Type {
		case "string", "integer", "number", "boolean":
		default:
			return fmt.Errorf("parameter %q: type must be string, integer, number or boolean", p.Name)
		}
		known[p.Name] = true
	}
	for _, a := range d.Command {
		for _, m := range rePlacehold.FindAllStringSubmatch(a, -1) {
			if !known[m[1]] {
				return fmt.Errorf("command uses {{%s}} but there is no such parameter", m[1])
			}
		}
	}
	return nil
}

type fileTool struct {
	def fileToolDef
	ws  string
}

func (t *fileTool) Spec() provider.ToolSpec {
	props := map[string]any{}
	var req []string
	for _, p := range t.def.Parameters {
		pr := prop(p.Type, p.Description)
		if len(p.Enum) > 0 {
			pr["enum"] = p.Enum
		}
		props[p.Name] = pr
		if p.Required {
			req = append(req, p.Name)
		}
	}
	return provider.ToolSpec{Name: t.def.Name, Description: t.def.Description, Schema: schema(props, req...)}
}

func (t *fileTool) NeedsApproval() bool { return true }
func (t *fileTool) OnceOnly() bool      { return false }

// argv builds the command line from the arguments of the call.
func (t *fileTool) argv(args json.RawMessage) ([]string, error) {
	var in map[string]any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	vals := map[string]string{}
	set := map[string]bool{}
	for _, p := range t.def.Parameters {
		v, given := in[p.Name]
		if !given && len(p.Default) > 0 {
			var d any
			if json.Unmarshal(p.Default, &d) == nil {
				v, given = d, true
			}
		}
		if !given || v == nil {
			if p.Required {
				return nil, fmt.Errorf("parameter %q is required", p.Name)
			}
			continue
		}
		s, err := paramString(p, v)
		if err != nil {
			return nil, err
		}
		if len(p.Enum) > 0 {
			ok := false
			for _, e := range p.Enum {
				ok = ok || e == s
			}
			if !ok {
				return nil, fmt.Errorf("parameter %q must be one of %s", p.Name, strings.Join(p.Enum, ", "))
			}
		}
		vals[p.Name], set[p.Name] = s, true
	}
	var out []string
	for _, a := range t.def.Command {
		if m := rePlacehold.FindStringSubmatch(a); m != nil && m[0] == a && !set[m[1]] {
			continue // a whole argument that is an optional parameter without a value: left out
		}
		out = append(out, rePlacehold.ReplaceAllStringFunc(a, func(ph string) string {
			return vals[ph[2:len(ph)-2]]
		}))
	}
	return out, nil
}

func paramString(p fileParam, v any) (string, error) {
	switch p.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return "", fmt.Errorf("parameter %q must be a string", p.Name)
		}
		if strings.ContainsRune(s, 0) {
			return "", fmt.Errorf("parameter %q has an invalid character", p.Name)
		}
		return s, nil
	case "integer":
		f, ok := v.(float64)
		if !ok || f != float64(int64(f)) {
			return "", fmt.Errorf("parameter %q must be an integer", p.Name)
		}
		return fmt.Sprintf("%d", int64(f)), nil
	case "number":
		f, ok := v.(float64)
		if !ok {
			return "", fmt.Errorf("parameter %q must be a number", p.Name)
		}
		return fmt.Sprintf("%g", f), nil
	case "boolean":
		b, ok := v.(bool)
		if !ok {
			return "", fmt.Errorf("parameter %q must be true or false", p.Name)
		}
		return fmt.Sprintf("%t", b), nil
	}
	return "", fmt.Errorf("parameter %q has an unknown type", p.Name)
}

// Describe shows the exact command line: this is what the user approves.
func (t *fileTool) Describe(args json.RawMessage) string {
	argv, err := t.argv(args)
	if err != nil {
		return t.def.Name + " (" + err.Error() + ")"
	}
	return "$ " + strings.Join(argv, " ")
}

func (t *fileTool) Run(ctx context.Context, args json.RawMessage) (string, error) {
	argv, err := t.argv(args)
	if err != nil {
		return "", err
	}
	timeout := time.Duration(t.def.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	if timeout > 600*time.Second {
		timeout = 600 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	cmd.Dir = t.ws
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err = cmd.Run()
	out := truncate(buf.String(), 30000)
	switch {
	case cctx.Err() == context.DeadlineExceeded:
		return out + fmt.Sprintf("\n[timed out after %s]", timeout), fmt.Errorf("timed out")
	case err != nil:
		if ee, ok := err.(*exec.ExitError); ok {
			return out + fmt.Sprintf("\n[exit code %d]", ee.ExitCode()), fmt.Errorf("exit code %d", ee.ExitCode())
		}
		return out, err
	}
	if out == "" {
		out = "(no output)"
	}
	return out + "\n[exit code 0]", nil
}

// LoadFileTools reads <dir>/*.json. A file that is not valid is skipped and reported in problems,
// so a typo in one tool never takes the others away. The tools run in the folder workspace.
func LoadFileTools(dir, workspace string) (list []Tool, problems []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	seen := map[string]bool{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			problems = append(problems, n+": "+err.Error())
			continue
		}
		var def fileToolDef
		if err := json.Unmarshal(b, &def); err != nil {
			problems = append(problems, n+": "+err.Error())
			continue
		}
		if err := def.validate(); err != nil {
			problems = append(problems, n+": "+err.Error())
			continue
		}
		if seen[def.Name] {
			problems = append(problems, n+": the tool "+def.Name+" is already defined by another file")
			continue
		}
		seen[def.Name] = true
		list = append(list, &fileTool{def: def, ws: workspace})
	}
	return list, problems
}
