package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWrAPIAsk(t *testing.T) {
	var got map[string]any
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"answer":"hi","driver":"google-ai","session":"s1","elapsed_ms":1500,"sources":[{"url":"https://x"}]}`))
	}))
	defer srv.Close()

	p, err := New("wrapi", Settings{URL: srv.URL, Token: "tok", Driver: "pool", Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	a, err := p.Ask(context.Background(), Request{Role: "be brief", Context: "word", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/ask" || got["ephemeral"] != true || got["driver"] != "pool" || auth != "Bearer tok" {
		t.Fatalf("one-shot request wrong: path=%s body=%v auth=%q", path, got, auth)
	}
	// Single-word context must stay literal (WrAPI reads whitespace-free values as prompt names).
	if c, _ := got["context"].(string); !strings.ContainsAny(strings.TrimSpace(c), " \t\r\n") {
		t.Fatalf("context %q would be read as a prompt name", c)
	}
	if a.Text != "hi" || a.Driver != "google-ai" || a.Elapsed != 1500*time.Millisecond || len(a.Sources) != 1 || a.Session != "" {
		t.Fatalf("answer wrong: %+v", a)
	}

	a, err = p.Ask(context.Background(), Request{Prompt: "again", Session: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/say" || got["session"] != "s1" || got["ephemeral"] != nil || a.Session != "s1" {
		t.Fatalf("session request wrong: path=%s body=%v answer=%+v", path, got, a)
	}
}

func TestWrAPIErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"site down"}`))
	}))
	defer srv.Close()
	p, _ := New("wrapi", Settings{URL: srv.URL})
	if _, err := p.Ask(context.Background(), Request{Prompt: "x"}); err == nil || !strings.Contains(err.Error(), "site down") {
		t.Fatalf("want HTTP error with message, got %v", err)
	}
	if _, err := p.Ask(context.Background(), Request{}); err != ErrEmptyPrompt {
		t.Fatalf("want ErrEmptyPrompt, got %v", err)
	}
	dead, _ := New("wrapi", Settings{URL: "http://127.0.0.1:1"})
	if _, err := dead.Ask(context.Background(), Request{Prompt: "x"}); err == nil || !strings.Contains(err.Error(), "wrapi start") {
		t.Fatalf("want unreachable hint, got %v", err)
	}
}

func TestWrAPIDrivers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"chatgpt","wrapi":{"label":"ChatGPT","default":false}},{"id":"google-ai","wrapi":{"label":"Google AI Mode","default":true}}]}`))
	}))
	defer srv.Close()
	p, _ := New("wrapi", Settings{URL: srv.URL})
	ds, err := p.Drivers(context.Background())
	if err != nil || len(ds) != 2 || !ds[1].Default || ds[0].Label != "ChatGPT" {
		t.Fatalf("drivers: %v %+v", err, ds)
	}
}

func TestOpenAIAsk(t *testing.T) {
	var got struct {
		Model    string        `json:"model"`
		Messages []chatMessage `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"model":"m1","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	p, _ := New("openai", Settings{URL: srv.URL + "/v1", Model: "m1"})
	a, err := p.Ask(context.Background(), Request{Role: "r", Context: "c", Prompt: "q"})
	if err != nil || a.Text != "ok" || a.Model != "m1" {
		t.Fatalf("%v %+v", err, a)
	}
	if got.Model != "m1" || len(got.Messages) != 2 || got.Messages[0].Role != "system" || !strings.Contains(got.Messages[0].Content, "c") {
		t.Fatalf("request: %+v", got)
	}
}

func TestUnknownProvider(t *testing.T) {
	if _, err := New("nope", Settings{}); err == nil || !strings.Contains(err.Error(), "wrapi") {
		t.Fatalf("want unknown provider listing names, got %v", err)
	}
}

func TestWrAPILimits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"data":[{"id":"google-ai","wrapi":{"default":true,"max_prompt":8192}},{"id":"pool","wrapi":{"max_prompt":null}}]}`))
			return
		}
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = w.Write([]byte(`{"error":"the prompt is too long: the system prompt, role and context take 8588 characters, the site takes 8192 in one message (choose shorter ones, or none)"}`))
	}))
	defer srv.Close()
	p, _ := New("wrapi", Settings{URL: srv.URL})
	l := p.(Limiter)
	if l.MaxPrompt(context.Background(), "") != 8192 || l.MaxPrompt(context.Background(), "pool") != 0 {
		t.Fatal("max_prompt per driver not read")
	}
	_, err := p.Ask(context.Background(), Request{Prompt: "x"})
	var tl *TooLongError
	if !errors.As(err, &tl) || tl.Have != 8588 || tl.Max != 8192 {
		t.Fatalf("want TooLongError 8588/8192, got %#v", err)
	}
}

func TestRouterProviderEnvContract(t *testing.T) {
	var model, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		model = body.Model
		_, _ = w.Write([]byte(`{"model":"auto","choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()
	t.Setenv("SZMELC_ROUTER_URL", srv.URL) // without /v1, as `szmelc-router env` prints it
	t.Setenv("SZMELC_ROUTER_KEY", "k1")
	t.Setenv("SZMELC_ROUTER_MODEL", "")
	for _, name := range []string{"szmelc-router", "router"} {
		p, err := New(name, Settings{})
		if err != nil {
			t.Fatal(err)
		}
		if p.Name() != "szmelc-router" {
			t.Fatalf("name %q", p.Name())
		}
		if _, err := p.Ask(context.Background(), Request{Prompt: "q"}); err != nil {
			t.Fatal(err)
		}
		if model != "auto" || !strings.Contains(auth, "k1") {
			t.Fatalf("model %q auth %q", model, auth)
		}
	}
	t.Setenv("SZMELC_ROUTER_URL", "")
	p, _ := New("szmelc-router", Settings{})
	if u := p.(*OpenAI).s.URL; u != DefaultRouterURL+"/v1" {
		t.Fatalf("default url %q", u)
	}
}
