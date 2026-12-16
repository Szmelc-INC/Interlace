package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultWrAPIURL is where `wrapi serve` listens by default.
const DefaultWrAPIURL = "http://127.0.0.1:8787"

func init() { Register("wrapi", newWrAPI) }

// WrAPI talks to the native WrAPI API (github.com/Szmelc-INC/WrAPI).
//
// One-shots go to POST /v1/ask with ephemeral=true so they leave no session
// behind; a Request with a Session goes to POST /v1/say, which begins or
// continues that conversation. Role and Context are sent as literal text,
// which WrAPI places before the first message under "## Your role" and
// "## Context".
type WrAPI struct {
	s Settings
	c *http.Client

	limitsOnce sync.Once
	limits     map[string]int // driver -> max_prompt; "" = the default driver
}

func newWrAPI(s Settings) (Provider, error) {
	if s.URL == "" {
		s.URL = DefaultWrAPIURL
	}
	// The server enforces timeout_s; the client waits a little longer.
	return &WrAPI{s: s, c: &http.Client{Timeout: s.Timeout + 30*time.Second}}, nil
}

// Name implements Provider.
func (w *WrAPI) Name() string { return "wrapi" }

// literal makes sure WrAPI reads a field as text, not as a prompt name:
// after trimming, it treats any value containing whitespace as literal, so
// a single token becomes a one-item Markdown list.
func literal(s string) string {
	s = strings.TrimSpace(s)
	if s != "" && !strings.ContainsAny(s, " \t\r\n") {
		s = "- " + s
	}
	return s
}

// Ask implements Provider.
func (w *WrAPI) Ask(ctx context.Context, r Request) (Answer, error) {
	if err := validate(r); err != nil {
		return Answer{}, err
	}
	body := map[string]any{
		"prompt":    r.Prompt,
		"timeout_s": max(1, int(w.s.Timeout.Seconds())),
		"run":       "interlace",
	}
	if role := literal(r.Role); role != "" {
		body["role"] = role
	}
	if c := literal(r.Context); c != "" {
		body["context"] = c
	}
	if d := first(r.Driver, w.s.Driver); d != "" {
		body["driver"] = d
	}
	path := "/v1/ask"
	if r.Session != "" {
		path, body["session"] = "/v1/say", r.Session
	} else {
		body["ephemeral"] = true
	}
	var out struct {
		Answer  string   `json:"answer"`
		Sources []Source `json:"sources"`
		Session string   `json:"session"`
		Driver  string   `json:"driver"`
		Partial bool     `json:"partial"`
		Elapsed int64    `json:"elapsed_ms"`
		Error   string   `json:"error"`
	}
	if err := call(ctx, w.c, http.MethodPost, join(w.s.URL, path), w.s.Token, body, &out); err != nil {
		return Answer{}, w.wrap(err)
	}
	if out.Error != "" && out.Answer == "" {
		return Answer{}, fmt.Errorf("wrapi: %s", out.Error)
	}
	if strings.TrimSpace(out.Answer) == "" {
		return Answer{}, errors.New("wrapi: empty answer")
	}
	a := Answer{
		Text: out.Answer, Sources: out.Sources, Driver: out.Driver,
		Partial: out.Partial, Elapsed: time.Duration(out.Elapsed) * time.Millisecond,
	}
	if r.Session != "" {
		a.Session = out.Session
	}
	return a, nil
}

// Drivers implements Provider using the OpenAI-style model list, which
// WrAPI extends with a "wrapi" object per site.
func (w *WrAPI) Drivers(ctx context.Context) ([]Driver, error) {
	var out struct {
		Data []struct {
			ID    string `json:"id"`
			WrAPI struct {
				Label   string `json:"label"`
				Default bool   `json:"default"`
			} `json:"wrapi"`
		} `json:"data"`
	}
	if err := call(ctx, w.c, http.MethodGet, join(w.s.URL, "/v1/models"), w.s.Token, nil, &out); err != nil {
		return nil, w.wrap(err)
	}
	ds := make([]Driver, 0, len(out.Data))
	for _, d := range out.Data {
		ds = append(ds, Driver{ID: d.ID, Label: d.WrAPI.Label, Default: d.WrAPI.Default})
	}
	return ds, nil
}

// tooLong matches WrAPI's 413 message: "… take 8588 characters, the site
// takes 8192 in one message …".
var tooLong = regexp.MustCompile(`(\d+) characters.*?takes (\d+)`)

// MaxPrompt implements Limiter from the max_prompt WrAPI publishes per site
// in /v1/models. Pools and chains have no fixed limit (0).
func (w *WrAPI) MaxPrompt(ctx context.Context, driver string) int {
	w.limitsOnce.Do(func() {
		w.limits = map[string]int{}
		var out struct {
			Data []struct {
				ID    string `json:"id"`
				WrAPI struct {
					Default   bool `json:"default"`
					MaxPrompt int  `json:"max_prompt"`
				} `json:"wrapi"`
			} `json:"data"`
		}
		if call(ctx, w.c, http.MethodGet, join(w.s.URL, "/v1/models"), w.s.Token, nil, &out) != nil {
			return
		}
		for _, d := range out.Data {
			w.limits[d.ID] = d.WrAPI.MaxPrompt
			if d.WrAPI.Default {
				w.limits[""] = d.WrAPI.MaxPrompt
			}
		}
	})
	return w.limits[first(driver, w.s.Driver)]
}

func (w *WrAPI) wrap(err error) error {
	var he *httpError
	if errors.As(err, &he) && he.Status == http.StatusRequestEntityTooLarge {
		e := &TooLongError{Msg: "wrapi: " + he.Error()}
		if m := tooLong.FindStringSubmatch(he.Body); m != nil {
			e.Have, _ = strconv.Atoi(m[1])
			e.Max, _ = strconv.Atoi(m[2])
		}
		return e
	}
	if errors.As(err, &he) {
		return fmt.Errorf("wrapi: %w", err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("wrapi at %s is not reachable (start it with `wrapi start`): %w", w.s.URL, err)
}

func first(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
