package integration

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

var fixtures = map[string]string{
	"wrapi version":                       "v0.22.0\n",
	"wrapi status --json":                 `{"server":{"status":"ok","browser":"running","model":"wrapi/google-ai"},"service":"active","sessions":42}`,
	"wrapi drivers --json":                `[{"id":"alice","wrapi":{"excluded":"not in the pool"}},{"id":"google-ai","wrapi":{"excluded":""}}]`,
	"szmelc-router --version":             "szmelc-router version 2.3.0 (commit 97c0c13)\n",
	"szmelc-router --json providers list": `[{"name":"llm7","kind":"keyless"},{"name":"groq","kind":"api"}]`,
	"szmelc-router --json mode":           `{"mode":"live"}`,
	"agentic --version":                   "agentic version v0.4.0-29-g8886195\n",
	"agentic --json provider list":        `[{"name":"claude","state":"lean"},{"name":"groq","state":"ok"}]`,
	"szmelc --version":                    "szmelc 0.12.1-6-gbc1d681\n",
	"szmelc agent --json":                 `[{"part":"WrAPI","state":"ready"},{"part":"szmelc code","state":"missing"}]`,
	"szmelc-code --version":               "2.4.0\n",
	"szmelc-code profile list":            "Profiles (/x):\n  cc        Claude Code compatible\n* default   szmelc defaults\n\nTemplates (created on first use):\n  qwen  Qwen\n",
}

func fake(t *testing.T, missing ...string) {
	t.Helper()
	oldRun, oldLook := Run, LookPath
	t.Cleanup(func() { Run, LookPath = oldRun, oldLook })
	Run = func(_ context.Context, name string, args ...string) ([]byte, error) {
		k := strings.Join(append([]string{name}, args...), " ")
		if out, ok := fixtures[k]; ok {
			return []byte(out), nil
		}
		return nil, errors.New("unexpected call: " + k)
	}
	LookPath = func(p string) (string, error) {
		for _, m := range missing {
			if p == m {
				return "", exec.ErrNotFound
			}
		}
		return "/bin/" + p, nil
	}
}

func byID(sts []Status) map[string]Status {
	m := map[string]Status{}
	for _, s := range sts {
		m[s.ID] = s
	}
	return m
}

func TestAdapters(t *testing.T) {
	fake(t, "szmelc-code")
	sts, err := All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 5 {
		t.Fatalf("want 5 integrations, got %d", len(sts))
	}
	m := byID(sts)
	for id, want := range map[string]struct {
		state   State
		version string
		summary string
	}{
		"wrapi":         {OK, "v0.22.0", "1 drivers in the pool, 42 sessions"},
		"szmelc-router": {OK, "2.3.0", "2 providers, mode live"},
		"agentic":       {OK, "v0.4.0-29-g8886195", "2 providers (1 lean, 1 ok)"},
		"szmelc":        {Warn, "0.12.1-6-gbc1d681", "not ready: szmelc code"},
		"szmelc-code":   {Missing, "", "not installed"},
	} {
		s := m[id]
		if s.State != want.state || s.Version != want.version || !strings.Contains(s.Summary, want.summary) {
			t.Errorf("%s: got %s %q %q (err %q), want %s %q ~%q", id, s.State, s.Version, s.Summary, s.Error, want.state, want.version, want.summary)
		}
	}
	md := Markdown(sts)
	for _, w := range []string{"| wrapi | ok | v0.22.0 |", "## Szmelc Core", "`wrapi daemon start`"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown lacks %q:\n%s", w, md)
		}
	}
}

func TestSzmelcCodeProfiles(t *testing.T) {
	fake(t)
	sts, err := All(context.Background(), "szmelc-code")
	if err != nil {
		t.Fatal(err)
	}
	if s := sts[0]; s.State != OK || s.Summary != "profile default, 2 profiles" {
		t.Fatalf("got %+v", s)
	}
}

func TestProbeErrorAndUnknown(t *testing.T) {
	fake(t)
	Run = func(_ context.Context, name string, args ...string) ([]byte, error) {
		return nil, errors.New(name + ": timed out")
	}
	sts, _ := All(context.Background(), "agentic")
	if s := sts[0]; s.State != Error || !strings.Contains(s.Error, "timed out") {
		t.Fatalf("got %+v", s)
	}
	if _, err := All(context.Background(), "nope"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("want ErrUnknown, got %v", err)
	}
}

func TestExecRunTimeout(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("no sleep")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := execRun(ctx, "sleep", "5")
	if err == nil || !strings.Contains(err.Error(), "timed out") || time.Since(start) > 3*time.Second {
		t.Fatalf("err %v after %s", err, time.Since(start))
	}
}
