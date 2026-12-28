package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

// TestMain turns the test binary into a fake wrapi when FAKE_WRAPI=1, so
// the exec adapter is tested without WrAPI installed.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_WRAPI") == "1" {
		os.Exit(fakeWrapi(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeWrapi(args []string) int {
	all := strings.Join(args, " ")
	enc := json.NewEncoder(os.Stdout)
	switch {
	case args[0] == "chain" && strings.HasSuffix(all, " list"):
		fmt.Println(`[{"name":"council","about":"Ask several AIs","inputs":[{"name":"question","required":true}],"source":"bundled"}]`)
	case args[0] == "prompt" && strings.HasSuffix(all, " list"):
		fmt.Println(`[{"name":"role/coder","about":"writes code","source":"built-in"}]`)
	case args[0] == "chain" && strings.Contains(all, " show "):
		fmt.Println("# council template")
	case args[0] == "chain" && strings.Contains(all, " run fail"):
		fmt.Println(`{"type":"step","chain":"fail","step":"one","ok":false}`)
		fmt.Fprintln(os.Stderr, "chain fail: step one: boom")
		return 1
	case args[0] == "chain" && strings.Contains(all, " run "):
		in, _ := io.ReadAll(os.Stdin)
		_ = enc.Encode(map[string]any{"type": "step", "chain": "council", "step": "ask", "ok": true})
		fmt.Println("not json noise")
		_ = enc.Encode(map[string]any{"type": "done", "chain": "council", "ok": true,
			"text": "CHAIN addr=" + os.Getenv("WRAPI_ADDR") + " args=" + all + " in=" + string(in)})
	case args[0] == "agent" && strings.Contains(all, "halt"):
		_ = enc.Encode(map[string]any{"type": "action", "step": 1, "action": map[string]string{"tool": "read", "arg": "go.mod"}, "ok": true})
		_ = enc.Encode(map[string]any{"type": "error", "run": "agent-1", "text": "site refused"})
		return 1
	case args[0] == "agent" && strings.Contains(all, " run "):
		_ = enc.Encode(map[string]any{"type": "action", "step": 2, "action": map[string]string{"tool": "edit", "arg": "main.go"}, "ok": true})
		_ = enc.Encode(map[string]any{"type": "done", "step": 3, "ok": true, "text": "AGENT " + all})
	case all == "agent -json ps":
		fmt.Println(`[{"id":"agent-1","task":"fix it","dir":"/srv","status":"running","step":4,"updated":"2026-12-16T10:00:00Z"}]`)
	case all == "chain -json ps":
		fmt.Println(`[{"id":"chain-1","chain":"council","status":"stopped","round":2,"updated":"2026-12-16T11:00:00Z"}]`)
	case all == "agent -json -n 50 log agent-1":
		fmt.Println(`{"type":"action","step":1,"action":{"tool":"read","arg":"a.go"},"ok":true}`)
		fmt.Println(`{"type":"done","step":2,"ok":true,"text":"fixed"}`)
	case all == "agent stop agent-1", all == "chain -bg resume chain-1":
	case all == "history -json -n 5 list":
		fmt.Println(`[{"id":"c1","title":"hello","drivers":["google-ai"],"turns":2,"last":"2026-12-16T09:00:00Z"}]`)
	case all == "history export c1":
		fmt.Println("# hello")
	default:
		fmt.Fprintln(os.Stderr, "unknown:", all)
		return 2
	}
	return 0
}

func fake(t *testing.T) *WrAPI {
	t.Helper()
	t.Setenv("FAKE_WRAPI", "1")
	p, err := New("wrapi", Settings{URL: "http://127.0.0.1:9999/", Bin: os.Args[0], Driver: "pool"})
	if err != nil {
		t.Fatal(err)
	}
	return p.(*WrAPI)
}

func TestWrAPICLIListsAndShows(t *testing.T) {
	w := fake(t)
	ctx := context.Background()
	cs, err := w.Chains(ctx)
	if err != nil || len(cs) != 1 || cs[0].Name != "council" || !cs[0].Inputs[0].Required {
		t.Fatalf("chains: %+v %v", cs, err)
	}
	ps, err := w.Prompts(ctx)
	if err != nil || len(ps) != 1 || ps[0].Name != "role/coder" {
		t.Fatalf("prompts: %+v %v", ps, err)
	}
	if txt, err := w.ShowChain(ctx, "council"); err != nil || !strings.Contains(txt, "council template") {
		t.Fatalf("show: %q %v", txt, err)
	}
}

func TestWrAPICLIChain(t *testing.T) {
	w := fake(t)
	var evs []Event
	a, err := w.RunChain(context.Background(), ChainSpec{Name: "council", Input: "is it sound?", Dir: "/tmp", Write: true,
		Inputs: map[string]string{"goal": "x"}, Steering: Steering{Role: "reviewer"}}, func(e Event) { evs = append(evs, e) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"addr=127.0.0.1:9999", "-C /tmp", "-write", "-driver pool", "-role reviewer", "-i goal=x", "run council -", "in=is it sound?"} {
		if !strings.Contains(a.Text, want) {
			t.Errorf("chain answer lacks %q: %s", want, a.Text)
		}
	}
	if len(evs) != 2 || evs[0].Step != "ask" || evs[1].Type != "done" {
		t.Errorf("events: %+v", evs)
	}
	_, err = w.RunChain(context.Background(), ChainSpec{Name: "fail", Input: "x"}, nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("chain failure from stderr: %v", err)
	}
}

func TestWrAPICLIAgent(t *testing.T) {
	w := fake(t)
	var evs []Event
	a, err := w.RunAgent(context.Background(), AgentSpec{Task: "start the server", Dir: "/srv", ReadOnly: true, NoRun: true},
		func(e Event) { evs = append(evs, e) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-C /srv", "-read-only", "-no-run", "run start the server"} {
		if !strings.Contains(a.Text, want) {
			t.Errorf("agent answer lacks %q: %s", want, a.Text)
		}
	}
	if strings.Contains(a.Text, "-net") {
		t.Errorf("flags: %s", a.Text)
	}
	if strings.Contains(a.Text, "-steps") || strings.Contains(a.Text, "-timeout") {
		t.Errorf("default limits must not be passed: %s", a.Text)
	}
	un, err := w.RunAgent(context.Background(), AgentSpec{Task: "t", Dir: "/srv", Steps: Unlimited, Timeout: Unlimited}, nil)
	if err != nil || !strings.Contains(un.Text, "-steps 0 ") || !strings.Contains(un.Text, "-timeout 0 ") {
		t.Errorf("unlimited: %v %s", err, un.Text)
	}
	if len(evs) != 2 || evs[0].Tool != "edit" || evs[0].Arg != "main.go" || evs[0].Step != "2" {
		t.Errorf("agent events: %+v", evs)
	}
	if _, err := w.RunAgent(context.Background(), AgentSpec{Task: "halt", Dir: "/srv"}, nil); err == nil || !strings.Contains(err.Error(), "site refused") {
		t.Errorf("agent error event: %v", err)
	}
	if _, err := w.RunAgent(context.Background(), AgentSpec{Task: "x"}, nil); err == nil {
		t.Error("agent without dir")
	}
}

func TestWrAPICLIMissingBinary(t *testing.T) {
	p, _ := New("wrapi", Settings{Bin: "/nonexistent/wrapi"})
	if _, err := p.(*WrAPI).Chains(context.Background()); err == nil || !strings.Contains(err.Error(), "wrapi") {
		t.Fatalf("missing binary: %v", err)
	}
}

func TestWrAPIRunsAndHistory(t *testing.T) {
	w := fake(t)
	ctx := context.Background()
	rs, err := w.Runs(ctx)
	if err != nil || len(rs) != 2 || rs[0].ID != "chain-1" || rs[1].Kind != "agent" || !rs[1].Active() || rs[1].Step != 4 {
		t.Fatalf("runs: %+v %v", rs, err)
	}
	evs, err := w.RunLog(ctx, "agent", "agent-1", 50)
	if err != nil || len(evs) != 2 || evs[0].Tool != "read" || evs[1].Text != "fixed" {
		t.Fatalf("log: %+v %v", evs, err)
	}
	if err := w.StopRun(ctx, "agent", "agent-1"); err != nil {
		t.Fatal(err)
	}
	if err := w.ResumeRun(ctx, "chain", "chain-1"); err != nil {
		t.Fatal(err)
	}
	if err := w.StopRun(ctx, "bogus", "x"); err == nil {
		t.Fatal("bad kind accepted")
	}
	cs, err := w.Conversations(ctx, 5)
	if err != nil || len(cs) != 1 || cs[0].Title != "hello" {
		t.Fatalf("conversations: %+v %v", cs, err)
	}
	if txt, err := w.ConversationText(ctx, "c1"); err != nil || !strings.Contains(txt, "# hello") {
		t.Fatalf("export: %q %v", txt, err)
	}
}
