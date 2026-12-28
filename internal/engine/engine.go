// Package engine is the one pipeline every front end (CLI, TUI, future
// MCP/HTTP) calls:
//
//	input ─▶ target.Inspect ─▶ skill.Select ─▶ compose.Build ─▶ policy ─▶ provider.Ask ─▶ Result
//
// Front ends never call the stages directly, so a stage can change without
// touching them.
package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/compose"
	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/history"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/policy"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/skill"
	"github.com/Szmelc-INC/Interlace/internal/target"
	"github.com/Szmelc-INC/Interlace/internal/wiki"
)

// Job is one request from a front end.
type Job struct {
	Recipe   string   `json:"recipe"`
	Input    string   `json:"input"`
	Question string   `json:"question,omitempty"`
	Skills   []string `json:"skills,omitempty"` // forced skills
	NoSkills bool     `json:"no_skills,omitempty"`
	Session  string   `json:"session,omitempty"`
	Driver   string   `json:"driver,omitempty"` // overrides the configured driver
	Save     bool     `json:"save,omitempty"`   // also store the answer in the wiki
	// Runner overrides the recipe's runner: ask, agent or chain:NAME.
	Runner string `json:"runner,omitempty"`
	// Steering picks WrAPI system/role/context prompts for agents and chains.
	Steering provider.Steering `json:"steering,omitempty"`
	// Inputs are named chain inputs.
	Inputs map[string]string `json:"inputs,omitempty"`
	// Steps and AgentTime limit an agent run (0: the provider's default,
	// provider.Unlimited: no limit).
	Steps     int           `json:"steps,omitempty"`
	AgentTime time.Duration `json:"agent_time,omitempty"`
	// OnEvent receives agent and chain progress.
	OnEvent provider.OnEvent `json:"-"`
}

// Plan is everything decided before the provider is called.
type Plan struct {
	Job     Job            `json:"job"`
	Recipe  recipe.Recipe  `json:"recipe"`
	Target  target.Target  `json:"target"`
	Matches []skill.Match  `json:"matches,omitempty"`
	Prompt  compose.Prompt `json:"prompt"`
	// Runner is the effective runner (ask when the provider cannot run the
	// one asked for; Note says why).
	Runner string `json:"runner"`
	Note   string `json:"note,omitempty"`

	language string // answer language for compose
}

// Result is a finished job.
type Result struct {
	Plan   Plan            `json:"plan"`
	Answer provider.Answer `json:"answer"`
	Saved  *wiki.Entry     `json:"saved,omitempty"`
}

// Engine wires the stages together.
type Engine struct {
	Config   config.Config
	Policy   policy.Level
	Skills   *skill.Store
	Provider provider.Provider
	Wiki     wiki.Store
	// History records every executed job; nil turns recording off.
	History *history.Store
}

// WikiDir is the default wiki root. Writing there is allowed under every
// policy: it is Interlace's own data, not the target.
func WikiDir() string { return filepath.Join(config.DataDir(), "wiki") }

// New builds an engine from configuration; cwd locates project skills.
func New(c config.Config, cwd string) (*Engine, error) {
	lvl, err := policy.Parse(c.Policy)
	if err != nil {
		return nil, err
	}
	p, err := provider.New(c.Provider, provider.Settings{
		URL: c.URL, Token: c.Token, Driver: c.Driver, Model: c.Model,
		Timeout: time.Duration(c.TimeoutSec) * time.Second, Bin: c.WrAPIBin,
	})
	if err != nil {
		return nil, err
	}
	e := &Engine{Config: c, Policy: lvl, Skills: skill.Load(c.SkillLayers(cwd)), Provider: p,
		Wiki: wiki.Open(WikiDir())}
	if c.History {
		e.History = history.Open(config.HistoryFile())
	}
	return e, nil
}

// Inspect only detects the target.
func (e *Engine) Inspect(ctx context.Context, input string) (target.Target, error) {
	o := target.DefaultOptions()
	o.Policy = e.Policy
	return target.Inspect(ctx, input, o)
}

// Plan inspects, selects skills and composes, without calling the provider.
func (e *Engine) Plan(ctx context.Context, j Job) (Plan, error) {
	r, err := recipe.MustGet(j.Recipe)
	if err != nil {
		return Plan{}, err
	}
	if r.Question == "required" && strings.TrimSpace(j.Question) == "" {
		return Plan{}, fmt.Errorf("recipe %q needs a question", r.Name)
	}
	t, err := e.Inspect(ctx, j.Input)
	if err != nil {
		return Plan{}, err
	}
	var ms []skill.Match
	if !j.NoSkills || len(j.Skills) > 0 {
		all, err := e.Skills.Select(t, j.Skills)
		if err != nil {
			return Plan{}, err
		}
		ms = all
		if j.NoSkills {
			ms = all[:len(j.Skills)]
		}
	}
	pl := Plan{Job: j, Recipe: r, Target: t, Matches: ms, language: i18n.AnswerLanguage(e.Config.AnswerLanguage)}
	if pl.Runner, pl.Note, err = e.runner(r, j); err != nil {
		return Plan{}, err
	}
	pl.Prompt = pl.compose(e.Config.MaxChars)
	if lim, ok := e.Provider.(provider.Limiter); ok {
		if max := lim.MaxPrompt(ctx, j.Driver); max > 0 {
			room := max - len(pl.Prompt.Role) - len(pl.Prompt.Task) - limitReserve
			if len(pl.Prompt.Context) > room {
				pl.Prompt = pl.compose(room)
			}
		}
	}
	return pl, nil
}

// limitReserve leaves room for what the backend adds to a message (WrAPI's
// own system prompt and site notes).
const limitReserve = 1500

// minContext is the smallest context worth sending after shrinking.
const minContext = 600

func (pl Plan) compose(maxChars int) compose.Prompt {
	return compose.Build(compose.Input{Recipe: pl.Recipe, Target: pl.Target, Skills: pl.Matches,
		Question: pl.Job.Question, MaxChars: max(maxChars, minContext), Language: pl.language})
}

// ErrNotReady is returned for recipes whose engine side is a stub.
var ErrNotReady = errors.New("not implemented yet")

// Run plans the job, checks the policy and asks the provider.
func (e *Engine) Run(ctx context.Context, j Job) (Result, error) {
	pl, err := e.Plan(ctx, j)
	if err != nil {
		return Result{}, err
	}
	return e.Execute(ctx, pl)
}

// Execute sends an existing plan and records it in the history.
func (e *Engine) Execute(ctx context.Context, pl Plan) (Result, error) {
	start := time.Now()
	res, err := e.execute(ctx, pl)
	e.record(ctx, res, err, time.Since(start))
	return res, err
}

func (e *Engine) execute(ctx context.Context, pl Plan) (Result, error) {
	if err := policy.Check(e.Policy, pl.Recipe.Needs, "recipe "+pl.Recipe.Name); err != nil {
		return Result{Plan: pl}, err
	}
	if !pl.Recipe.Ready {
		return Result{Plan: pl}, fmt.Errorf("recipe %q: %w", pl.Recipe.Name, ErrNotReady)
	}
	var a provider.Answer
	var err error
	switch {
	case pl.Runner == recipe.RunAgent:
		a, err = e.runAgent(ctx, pl)
	case strings.HasPrefix(pl.Runner, recipe.RunChain):
		a, err = e.runChain(ctx, pl)
	default:
		a, err = e.ask(ctx, pl)
	}
	var tl *provider.TooLongError
	if errors.As(err, &tl) && pl.Runner == recipe.RunAsk {
		// The backend counts things we cannot see; shrink by what it says
		// was too much (or by a quarter) and try once more.
		excess := tl.Have - tl.Max
		if tl.Have == 0 || tl.Max == 0 || excess <= 0 {
			excess = len(pl.Prompt.Context) / 4
		}
		if next := len(pl.Prompt.Context) - excess - 300; next >= minContext {
			pl.Prompt = pl.compose(next)
			a, err = e.ask(ctx, pl)
		}
	}
	if err != nil {
		return Result{Plan: pl}, err
	}
	res := Result{Plan: pl, Answer: a}
	if pl.Recipe.Output == recipe.Wiki || pl.Job.Save {
		en, err := e.save(pl, a)
		if err != nil {
			return res, fmt.Errorf("saving to the wiki: %w", err)
		}
		res.Saved = &en
	}
	return res, nil
}

func (e *Engine) ask(ctx context.Context, pl Plan) (provider.Answer, error) {
	return e.Provider.Ask(ctx, provider.Request{
		Role: pl.Prompt.Role, Context: pl.Prompt.Context, Prompt: pl.Prompt.Task,
		Session: pl.Job.Session, Driver: pl.Job.Driver,
	})
}

// save stores an answer as the page named after the recipe.
func (e *Engine) save(pl Plan, a provider.Answer) (wiki.Entry, error) {
	if e.Wiki == nil {
		return wiki.Entry{}, errors.New("no wiki store configured")
	}
	if strings.TrimSpace(a.Text) == "" {
		return wiki.Entry{}, errors.New("empty answer")
	}
	t := pl.Target
	driver := a.Driver
	if driver == "" {
		driver = a.Model
	}
	return e.Wiki.Put(wiki.Entry{
		Slug: wiki.Slug(t), Target: t.Name, Kind: string(t.Kind), Path: t.Path,
		Recipe: pl.Recipe.Name, Driver: driver, TargetInfo: &t,
	}, a.Text)
}

// record appends a finished job to the history. Policy refusals, stubs and
// cancelled jobs never reached a provider and are not recorded; a failing
// history file never fails the job.
func (e *Engine) record(ctx context.Context, res Result, err error, d time.Duration) {
	var denied *policy.DeniedError
	if e.History == nil || ctx.Err() != nil || errors.As(err, &denied) || errors.Is(err, ErrNotReady) {
		return
	}
	pl := res.Plan
	r := history.Record{
		Recipe: pl.Recipe.Name, Group: string(pl.Recipe.Group), Runner: pl.Runner,
		Input: pl.Job.Input, Target: pl.Target.Name, Kind: string(pl.Target.Kind),
		Question: pl.Job.Question, Provider: e.Provider.Name(), Driver: first(res.Answer.Driver, res.Answer.Model, pl.Job.Driver),
		Session: res.Answer.Session, Chars: pl.Prompt.Chars, Elapsed: d, Answer: res.Answer.Text,
	}
	if err != nil {
		r.Error = err.Error()
	}
	if res.Saved != nil {
		r.Saved = res.Saved.File
	}
	_, _ = e.History.Append(r)
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
