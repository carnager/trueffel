package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOllama(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"a","capabilities":["completion"]},{"name":"embed","capabilities":["embedding"]},{"name":"old"}]}`))
		case "/api/chat":
			var b struct {
				Model   string
				Stream  bool
				Format  map[string]any
				Options struct {
					Ctx int `json:"num_ctx"`
				}
			}
			json.NewDecoder(r.Body).Decode(&b)
			if b.Model == "none" {
				w.WriteHeader(404)
				w.Write([]byte(`{"error":"model not found"}`))
				return
			}
			if b.Format["type"] != "object" || b.Stream || b.Options.Ctx < 16384 {
				t.Errorf("%+v", b)
			}
			w.Write([]byte(`{"message":{"content":"{\"x\":5}"}}`))
		}
	}))
	defer s.Close()
	ms, err := OllamaModels(t.Context(), s.URL+"/")
	if err != nil || strings.Join(ms, " ") != "a old" {
		t.Error(ms, err)
	}
	var v struct{ X int }
	b := Backend{Name: "ollama", Model: "a", URL: s.URL}
	if err := b.Run(t.Context(), strings.Repeat("x", 30000), `{"type":"object"}`, &v); err != nil || v.X != 5 {
		t.Error(v, err)
	}
	b.Model = "none"
	if err := b.Run(t.Context(), "", `{}`, &v); err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Error(err)
	}
}
