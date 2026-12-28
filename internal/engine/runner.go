package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/policy"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/target"
)

// runner resolves how a job is carried out. An unknown runner is an error;
// a runner the provider cannot do falls back to ask with a note.
func (e *Engine) runner(r recipe.Recipe, j Job) (string, string, error) {
	want := strings.TrimSpace(j.Runner)
	if want == "" {
		want = r.Runner
	}
	chain := strings.TrimSpace(strings.TrimPrefix(want, recipe.RunChain))
	switch {
	case want == "" || want == recipe.RunAsk:
		return recipe.RunAsk, "", nil
	case want == recipe.RunAgent:
		if _, ok := e.Provider.(provider.Agenter); !ok {
			return recipe.RunAsk, fmt.Sprintf("provider %s cannot run agents; asking instead", e.Provider.Name()), nil
		}
		return want, "", nil
	case strings.HasPrefix(want, recipe.RunChain) && chain != "":
		if _, ok := e.Provider.(provider.Chainer); !ok {
			return recipe.RunAsk, fmt.Sprintf("provider %s cannot run chains; asking instead", e.Provider.Name()), nil
		}
		return recipe.RunChain + chain, "", nil
	}
	return "", "", fmt.Errorf("unknown runner %q (want ask, agent or chain:NAME)", want)
}

// AgentPermissions maps the policy onto what a WrAPI agent may do: read
// changes nothing and runs nothing, write edits files but runs nothing,
// exec also runs commands, full also lets them use the network.
func AgentPermissions(l policy.Level) (readOnly, noRun, net bool) {
	return l < policy.Write, l < policy.Exec, l >= policy.Full
}

// workDir is the directory an agent or chain works on.
func workDir(t target.Target) (string, error) {
	switch t.Kind {
	case target.KindDir:
		return t.Path, nil
	case target.KindFile:
		return filepath.Dir(t.Path), nil
	}
	return "", fmt.Errorf("an agent works on a directory; %s is a %s (point it at a directory or file)", t.Name, t.Kind)
}

func (e *Engine) runAgent(ctx context.Context, pl Plan) (provider.Answer, error) {
	dir, err := workDir(pl.Target)
	if err != nil {
		return provider.Answer{}, err
	}
	ro, noRun, net := AgentPermissions(e.Policy)
	st := pl.Job.Steering
	st.Role = first(st.Role, pl.Prompt.Role)
	st.Context = first(st.Context, pl.Prompt.Context)
	return e.Provider.(provider.Agenter).RunAgent(ctx, provider.AgentSpec{
		Task: pl.Prompt.Task, Dir: dir, Driver: pl.Job.Driver,
		ReadOnly: ro, NoRun: noRun, Net: net, Steps: pl.Job.Steps, Timeout: pl.Job.AgentTime, Steering: st,
	}, pl.Job.OnEvent)
}

// runChain sends the task and the composed context as the chain input. The
// steps of the chain keep their own roles unless the job steers them. The
// chain sees the target directory, and may change it under policy write.
func (e *Engine) runChain(ctx context.Context, pl Plan) (provider.Answer, error) {
	in := pl.Prompt.Task
	if c := strings.TrimSpace(pl.Prompt.Context); c != "" {
		in += "\n\n## Context\n\n" + c
	}
	spec := provider.ChainSpec{
		Name: strings.TrimPrefix(pl.Runner, recipe.RunChain), Input: in, Inputs: pl.Job.Inputs,
		Driver: pl.Job.Driver, Steering: pl.Job.Steering,
	}
	if pl.Target.Kind == target.KindDir {
		spec.Dir, spec.Write = pl.Target.Path, e.Policy >= policy.Write
	}
	return e.Provider.(provider.Chainer).RunChain(ctx, spec, pl.Job.OnEvent)
}
