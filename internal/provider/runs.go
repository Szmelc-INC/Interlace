package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"
)

// RunInfo is a background-capable agent or chain run kept by the backend.
type RunInfo struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`   // agent | chain
	Status  string    `json:"status"` // queued | running | done | stopped | failed | lost
	Title   string    `json:"title"`  // task or chain name
	Text    string    `json:"text,omitempty"`
	Dir     string    `json:"dir,omitempty"`
	Step    int       `json:"step,omitempty"`
	Updated time.Time `json:"updated"`
}

// Active reports whether the run is still going.
func (r RunInfo) Active() bool { return r.Status == "running" || r.Status == "queued" }

// RunManager lists, inspects, stops and resumes runs.
type RunManager interface {
	Runs(ctx context.Context) ([]RunInfo, error)
	RunLog(ctx context.Context, kind, id string, n int) ([]Event, error)
	StopRun(ctx context.Context, kind, id string) error
	ResumeRun(ctx context.Context, kind, id string) error // in the background
}

// Conversation is one stored backend conversation.
type Conversation struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Drivers []string  `json:"drivers,omitempty"`
	Runs    []string  `json:"runs,omitempty"`
	Turns   int       `json:"turns"`
	Last    time.Time `json:"last"`
}

// Historian reads the backend's own conversation history.
type Historian interface {
	Conversations(ctx context.Context, n int) ([]Conversation, error)
	ConversationText(ctx context.Context, id string) (string, error) // Markdown
}

var (
	_ RunManager = (*WrAPI)(nil)
	_ Historian  = (*WrAPI)(nil)
)

// Runs implements RunManager: agent and chain runs, newest first.
func (w *WrAPI) Runs(ctx context.Context) ([]RunInfo, error) {
	var agents []struct {
		ID      string    `json:"id"`
		Task    string    `json:"task"`
		Dir     string    `json:"dir"`
		Status  string    `json:"status"`
		Step    int       `json:"step"`
		Text    string    `json:"text"`
		Created time.Time `json:"created"`
		Updated time.Time `json:"updated"`
	}
	if err := w.cliJSON(ctx, &agents, "agent", "-json", "ps"); err != nil {
		return nil, err
	}
	var chains []struct {
		ID      string    `json:"id"`
		Chain   string    `json:"chain"`
		Status  string    `json:"status"`
		Round   int       `json:"round"`
		Text    string    `json:"text"`
		Updated time.Time `json:"updated"`
	}
	if err := w.cliJSON(ctx, &chains, "chain", "-json", "ps"); err != nil {
		return nil, err
	}
	out := make([]RunInfo, 0, len(agents)+len(chains))
	for _, a := range agents {
		out = append(out, RunInfo{ID: a.ID, Kind: "agent", Status: a.Status, Title: a.Task, Text: a.Text, Dir: a.Dir,
			Step: a.Step, Updated: latest(a.Updated, a.Created)})
	}
	for _, c := range chains {
		out = append(out, RunInfo{ID: c.ID, Kind: "chain", Status: c.Status, Title: c.Chain, Text: c.Text, Step: c.Round, Updated: c.Updated})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

// RunLog implements RunManager: the last n events of a run.
func (w *WrAPI) RunLog(ctx context.Context, kind, id string, n int) ([]Event, error) {
	if err := checkKind(kind); err != nil {
		return nil, err
	}
	text, err := w.cliText(ctx, kind, "-json", "-n", strconv.Itoa(max(1, n)), "log", id)
	if err != nil {
		return nil, err
	}
	decode := decodeAgentEvent
	if kind == "chain" {
		decode = decodeChainEvent
	}
	var evs []Event
	for _, line := range bytes.Split([]byte(text), []byte("\n")) {
		if line = bytes.TrimSpace(line); len(line) > 0 && line[0] == '{' {
			if e, err := decode(line); err == nil {
				evs = append(evs, e)
			}
		}
	}
	return evs, nil
}

// StopRun implements RunManager.
func (w *WrAPI) StopRun(ctx context.Context, kind, id string) error {
	if err := checkKind(kind); err != nil {
		return err
	}
	_, err := w.cliText(ctx, kind, "stop", id)
	return err
}

// ResumeRun implements RunManager; the run goes on in the background.
func (w *WrAPI) ResumeRun(ctx context.Context, kind, id string) error {
	if err := checkKind(kind); err != nil {
		return err
	}
	_, err := w.cliText(ctx, kind, "-bg", "resume", id)
	return err
}

// Conversations implements Historian.
func (w *WrAPI) Conversations(ctx context.Context, n int) ([]Conversation, error) {
	var out []Conversation
	return out, w.cliJSON(ctx, &out, "history", "-json", "-n", strconv.Itoa(max(1, n)), "list")
}

// ConversationText implements Historian.
func (w *WrAPI) ConversationText(ctx context.Context, id string) (string, error) {
	return w.cliText(ctx, "history", "export", id)
}

func checkKind(kind string) error {
	if kind != "agent" && kind != "chain" {
		return fmt.Errorf("unknown run kind %q (agent or chain)", kind)
	}
	return nil
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func decodeChainEvent(line []byte) (Event, error) {
	var e struct {
		Time    time.Time `json:"time"`
		Type    string    `json:"type"`
		Run     string    `json:"run"`
		Chain   string    `json:"chain"`
		Step    string    `json:"step"`
		Round   int       `json:"round"`
		OK      bool      `json:"ok"`
		Text    string    `json:"text"`
		Session string    `json:"session"`
	}
	err := json.Unmarshal(line, &e)
	return Event{Time: e.Time, Type: e.Type, Run: e.Run, Chain: e.Chain, Step: e.Step, Round: e.Round,
		OK: e.OK, Text: e.Text, Session: e.Session}, err
}

func decodeAgentEvent(line []byte) (Event, error) {
	var e struct {
		Time   time.Time `json:"time"`
		Type   string    `json:"type"`
		Run    string    `json:"run"`
		Step   int       `json:"step"`
		Action *struct {
			Tool string `json:"tool"`
			Arg  string `json:"arg"`
		} `json:"action"`
		OK      bool   `json:"ok"`
		Text    string `json:"text"`
		Session string `json:"session"`
	}
	err := json.Unmarshal(line, &e)
	ev := Event{Time: e.Time, Type: e.Type, Run: e.Run, OK: e.OK, Text: e.Text, Session: e.Session}
	if e.Step > 0 {
		ev.Step = strconv.Itoa(e.Step)
	}
	if e.Action != nil {
		ev.Tool, ev.Arg = e.Action.Tool, e.Action.Arg
	}
	return ev, err
}
