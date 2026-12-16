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
}

// Plan is everything decided before the provider is called.
type Plan struct {
	Job     Job            `json:"job"`
	Recipe  recipe.Recipe  `json:"recipe"`
	Target  target.Target  `json:"target"`
	Matches []skill.Match  `json:"matches,omitempty"`
	Prompt  compose.Prompt `json:"prompt"`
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
		Timeout: time.Duration(c.TimeoutSec) * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &Engine{Config: c, Policy: lvl, Skills: skill.Load(c.SkillLayers(cwd)), Provider: p,
		Wiki: wiki.Open(WikiDir())}, nil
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
	p := compose.Build(compose.Input{Recipe: r, Target: t, Skills: ms, Question: j.Question, MaxChars: e.Config.MaxChars})
	return Plan{Job: j, Recipe: r, Target: t, Matches: ms, Prompt: p}, nil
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

// Execute sends an existing plan.
func (e *Engine) Execute(ctx context.Context, pl Plan) (Result, error) {
	if err := policy.Check(e.Policy, pl.Recipe.Needs, "recipe "+pl.Recipe.Name); err != nil {
		return Result{Plan: pl}, err
	}
	if !pl.Recipe.Ready {
		return Result{Plan: pl}, fmt.Errorf("recipe %q: %w", pl.Recipe.Name, ErrNotReady)
	}
	a, err := e.Provider.Ask(ctx, provider.Request{
		Role: pl.Prompt.Role, Context: pl.Prompt.Context, Prompt: pl.Prompt.Task,
		Session: pl.Job.Session, Driver: pl.Job.Driver,
	})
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
