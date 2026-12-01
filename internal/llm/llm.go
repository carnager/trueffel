// Package llm runs a prompt through an AI command line tool or Ollama and
// returns JSON.
//
// Prompts contain untrusted text (reviews, web pages), so every command line tool runs
// without tools or in a read-only sandbox, in an empty temporary directory.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Backend struct {
	Name, Model string
	URL         string // Ollama only
}

var Names = []string{"claude", "codex", "agy", "ollama"}

// Batch is how many reviews and characters a call takes. Local models have
// little context and lose track of long lists.
func (b Backend) Batch() (reviews, chars int) {
	if b.Name == "ollama" {
		return 8, 16_000
	}
	return 40, 80_000
}

// Run sends prompt and decodes the answer, which must match schema, into v.
func (b Backend) Run(ctx context.Context, prompt, schema string, v any) error {
	if b.Name == "ollama" {
		return b.ollama(ctx, prompt, schema, v)
	}
	dir, err := os.MkdirTemp("", "trueffel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	schemaFile := filepath.Join(dir, "schema.json")
	outFile := filepath.Join(dir, "out.json")
	if err := os.WriteFile(schemaFile, []byte(schema), 0o600); err != nil {
		return err
	}
	var args []string
	stdin := prompt
	switch b.Name {
	case "claude":
		args = []string{"-p", "--output-format", "json", "--json-schema", schema, "--tools", "",
			"--strict-mcp-config", "--setting-sources", "", "--disable-slash-commands",
			"--no-session-persistence", "--system-prompt", "You are a music critic. Answer only with the requested JSON."}
		if b.Model != "" {
			args = append(args, "--model", b.Model)
		}
	case "codex":
		args = []string{"exec", "--skip-git-repo-check", "--ephemeral", "--ignore-user-config",
			"-s", "read-only", "-C", dir, "--color", "never", "--output-schema", schemaFile, "-o", outFile}
		if b.Model != "" {
			args = append(args, "-m", b.Model)
		}
		args = append(args, "-")
	case "agy":
		args = []string{"--sandbox", "--mode", "plan", "--disable-slash-commands",
			"--output-format", "json", "--json-schema", schemaFile}
		if b.Model != "" {
			args = append(args, "--model", b.Model)
		}
		args = append(args, "-p", prompt)
		stdin = ""
	default:
		return fmt.Errorf("unknown backend %q (want one of %s)", b.Name, strings.Join(Names, ", "))
	}
	cmd := exec.CommandContext(ctx, b.Name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w: %s", b.Name, err, tail(errb.String()+out.String()))
	}
	raw := out.Bytes()
	if b.Name == "codex" {
		if raw, err = os.ReadFile(outFile); err != nil {
			return err
		}
	}
	if err := decode(raw, v); err != nil {
		return fmt.Errorf("%s: %w: %s", b.Name, err, tail(string(raw)))
	}
	return nil
}

// decode accepts the bare answer or a CLI envelope around it.
func decode(raw []byte, v any) error {
	var env map[string]json.RawMessage
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	if e, ok := env["is_error"]; ok && string(e) == "true" {
		return errors.New("tool reported an error")
	}
	for _, k := range []string{"structured_output", "structuredOutput", "result", "response"} {
		m, ok := env[k]
		if !ok || string(m) == "null" {
			continue
		}
		var s string
		if json.Unmarshal(m, &s) == nil {
			s = strings.TrimSpace(s)
			s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "```json"), "```"), "```")
			m = []byte(s)
		}
		return json.Unmarshal(m, v)
	}
	return json.Unmarshal(raw, v)
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 600 {
		s = "..." + s[len(s)-600:]
	}
	return s
}
