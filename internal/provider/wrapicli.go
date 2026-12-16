package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// WrAPI chains, agents and prompts have no HTTP API; they run in the wrapi
// program, which talks to the same server. The server address and token go
// through WRAPI_ADDR and WRAPI_TOKEN, and -json turns the progress into one
// event per line on stdout.

var (
	_ Chainer  = (*WrAPI)(nil)
	_ Agenter  = (*WrAPI)(nil)
	_ Prompter = (*WrAPI)(nil)
)

// Chains implements Chainer.
func (w *WrAPI) Chains(ctx context.Context) ([]ChainInfo, error) {
	var out []ChainInfo
	return out, w.cliJSON(ctx, &out, "chain", "-json", "list")
}

// ShowChain implements Chainer.
func (w *WrAPI) ShowChain(ctx context.Context, name string) (string, error) {
	return w.cliText(ctx, "chain", "show", name)
}

// Prompts implements Prompter.
func (w *WrAPI) Prompts(ctx context.Context) ([]PromptInfo, error) {
	var out []PromptInfo
	return out, w.cliJSON(ctx, &out, "prompt", "-json", "list")
}

// ShowPrompt implements Prompter.
func (w *WrAPI) ShowPrompt(ctx context.Context, name string) (string, error) {
	return w.cliText(ctx, "prompt", "show", name)
}

// RunChain implements Chainer. The input goes on stdin ("-").
func (w *WrAPI) RunChain(ctx context.Context, s ChainSpec, on OnEvent) (Answer, error) {
	if strings.TrimSpace(s.Name) == "" {
		return Answer{}, errors.New("chain name is required")
	}
	args := []string{"chain", "-json"}
	args = appendFlag(args, "-C", s.Dir)
	if s.Write {
		args = append(args, "-write")
	}
	args = appendFlag(args, "-driver", first(s.Driver, w.s.Driver))
	args = appendInt(args, "-asks", s.Asks)
	args = appendInt(args, "-rounds", s.Rounds)
	args = appendSteering(args, s.Steering)
	for k, v := range s.Inputs {
		args = append(args, "-i", k+"="+v)
	}
	args = append(args, "run", s.Name)
	if s.Input != "" {
		args = append(args, "-")
	}
	return w.stream(ctx, args, s.Input, on, func(line []byte) (Event, error) {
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
	})
}

// RunAgent implements Agenter.
func (w *WrAPI) RunAgent(ctx context.Context, s AgentSpec, on OnEvent) (Answer, error) {
	if strings.TrimSpace(s.Task) == "" {
		return Answer{}, ErrEmptyPrompt
	}
	if s.Dir == "" {
		return Answer{}, errors.New("agent needs a directory")
	}
	args := []string{"agent", "-json", "-C", s.Dir}
	for flag, on := range map[string]bool{"-read-only": s.ReadOnly, "-no-run": s.NoRun, "-net": s.Net} {
		if on {
			args = append(args, flag)
		}
	}
	args = appendFlag(args, "-driver", first(s.Driver, w.s.Driver))
	args = appendInt(args, "-steps", s.Steps)
	if s.Timeout > 0 {
		args = append(args, "-timeout", s.Timeout.String())
	}
	if len(s.Fn) > 0 {
		args = append(args, "-fn", strings.Join(s.Fn, ","))
	}
	args = appendSteering(args, s.Steering)
	// "run" keeps a task that begins with a verb (start, log, …) a task.
	args = append(args, "run", s.Task)
	return w.stream(ctx, args, "", on, func(line []byte) (Event, error) {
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
	})
}

// stream runs wrapi, passes each decoded event to on and returns the text
// of the "done" event. A failed run is reported from its "error" event or,
// when there is none (chains), from stderr.
func (w *WrAPI) stream(ctx context.Context, args []string, stdin string, on OnEvent, decode func([]byte) (Event, error)) (Answer, error) {
	cmd := w.command(ctx, args)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stderr tail
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Answer{}, err
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Answer{}, w.startErr(err)
	}
	var (
		a      Answer
		done   bool
		failed string
		last   string
	)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		ev, err := decode(line)
		if err != nil {
			continue
		}
		switch ev.Type {
		case "done":
			done, a.Text = true, ev.Text
		case "error":
			failed = ev.Text
		case "result":
			last = ev.Text
		case "session":
			a.Session = ev.Session
		}
		if a.Run == "" {
			a.Run = ev.Run
		}
		if on != nil {
			on(ev)
		}
	}
	_, _ = io.Copy(io.Discard, out)
	werr := cmd.Wait()
	a.Elapsed = time.Since(start)
	if ctx.Err() != nil {
		return a, ctx.Err()
	}
	if werr != nil || failed != "" {
		msg := first(failed, stderr.String(), fmt.Sprint(werr))
		return a, fmt.Errorf("wrapi %s: %s", args[0], strings.TrimSpace(msg))
	}
	if !done {
		a.Text, a.Partial = last, true
	}
	if strings.TrimSpace(a.Text) == "" {
		return a, fmt.Errorf("wrapi %s: no result", args[0])
	}
	return a, nil
}

func (w *WrAPI) cliJSON(ctx context.Context, v any, args ...string) error {
	text, err := w.cliText(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(text), v); err != nil {
		return fmt.Errorf("wrapi %s: unexpected output: %w", strings.Join(args, " "), err)
	}
	return nil
}

func (w *WrAPI) cliText(ctx context.Context, args ...string) (string, error) {
	cmd := w.command(ctx, args)
	var stderr tail
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("wrapi %s: %s", strings.Join(args, " "), first(strings.TrimSpace(stderr.String()), err.Error()))
		}
		return "", w.startErr(err)
	}
	return string(out), nil
}

// command prepares wrapi for the configured server. Cancelling ctx sends
// SIGINT so wrapi can store the run for `resume`; it is killed only if it
// has not ended 10 s later.
func (w *WrAPI) command(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, first(w.s.Bin, "wrapi"), args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGINT) }
	cmd.WaitDelay = 10 * time.Second
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "WRAPI_ADDR="+hostPort(w.s.URL))
	if w.s.Token != "" {
		cmd.Env = append(cmd.Env, "WRAPI_TOKEN="+w.s.Token)
	}
	return cmd
}

func (w *WrAPI) startErr(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("the wrapi program is not installed or not on PATH (config wrapi_bin, INTERLACE_WRAPI_BIN): %w", err)
	}
	return err
}

// hostPort turns http://127.0.0.1:8787/ into 127.0.0.1:8787, the form
// WRAPI_ADDR takes.
func hostPort(raw string) string {
	if raw == "" {
		raw = DefaultWrAPIURL
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(raw, "http://"), "https://"), "/")
}

func appendFlag(args []string, flag, v string) []string {
	if v = strings.TrimSpace(v); v != "" {
		args = append(args, flag, v)
	}
	return args
}

func appendInt(args []string, flag string, n int) []string {
	if n > 0 {
		args = append(args, flag, strconv.Itoa(n))
	}
	return args
}

func appendSteering(args []string, s Steering) []string {
	args = appendFlag(args, "-system", s.System)
	args = appendFlag(args, "-role", s.Role)
	return appendFlag(args, "-context", s.Context)
}

// tail keeps the last 4 KiB written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	return len(p), nil
}

func (t *tail) String() string { return string(t.b) }
