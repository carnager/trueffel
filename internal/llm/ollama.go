package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OllamaURL is where Ollama listens if nothing else is set.
const OllamaURL = "http://127.0.0.1:11434"

// CheckURL reports whether s can be the address of an Ollama server.
func CheckURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("the Ollama address must look like " + OllamaURL)
	}
	return nil
}

func address(base, path string) string {
	if base == "" {
		base = OllamaURL
	}
	return strings.TrimRight(base, "/") + path
}

// OllamaModels lists the installed models that can answer.
func OllamaModels(ctx context.Context, base string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", address(base, "/api/tags"), nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var v struct {
		Models []struct {
			Name         string
			Capabilities []string
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v); err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range v.Models {
		ok := len(m.Capabilities) == 0 // older servers do not tell
		for _, c := range m.Capabilities {
			ok = ok || c == "completion"
		}
		if ok {
			out = append(out, m.Name)
		}
	}
	return out, nil
}

func (b Backend) ollama(ctx context.Context, prompt, schema string, v any) error {
	if b.Model == "" {
		return errors.New("ollama: choose a model under Settings")
	}
	// room for the prompt at 3 characters a token, and for the answer
	size := 8192
	for size < len(prompt)/3+4096 && size < 65536 {
		size *= 2
	}
	raw, err := json.Marshal(map[string]any{
		"model": b.Model, "stream": false, "think": false, "format": json.RawMessage(schema),
		"messages": []map[string]string{
			{"role": "system", "content": "You are a music critic. Answer only with the requested JSON."},
			{"role": "user", "content": prompt},
		},
		"options": map[string]any{"temperature": 0, "num_ctx": size},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", address(b.URL, "/api/chat"), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("ollama: %w", err)
	}
	defer res.Body.Close()
	var a struct {
		Message struct{ Content string }
		Error   string
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&a); err != nil {
		return fmt.Errorf("ollama: %s: %w", res.Status, err)
	}
	if a.Error != "" {
		return errors.New("ollama: " + tail(a.Error))
	}
	if err := json.Unmarshal([]byte(a.Message.Content), v); err != nil {
		return fmt.Errorf("ollama: %w: %s", err, tail(a.Message.Content))
	}
	return nil
}
