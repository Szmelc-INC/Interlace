package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/wiki"
)

type runFlags struct {
	skills   []string
	noSkills bool
	dry      bool
	output   string
	session  string
	raw      bool
	save     bool
	runner   string
	steer    provider.Steering
	inputs   []string
	quiet    bool
	limits   limitFlags
}

func (a *app) addRunFlags(c *cobra.Command, f *runFlags) {
	c.Flags().StringSliceVarP(&f.skills, "skill", "s", nil, "always include these skills")
	c.Flags().BoolVar(&f.noSkills, "no-skills", false, "do not auto-select skills")
	c.Flags().BoolVarP(&f.dry, "dry-run", "n", false, "print the composed request instead of sending it")
	c.Flags().StringVarP(&f.output, "output", "o", "", "write the answer to FILE")
	c.Flags().StringVar(&f.session, "session", "", "continue a provider conversation (WrAPI session id)")
	c.Flags().BoolVar(&f.raw, "raw", false, "print the answer without Markdown rendering")
	c.Flags().BoolVar(&f.save, "save", false, "also store the answer in the local wiki (see: interlace pages)")
	c.Flags().StringVarP(&f.runner, "runner", "r", "", "how to carry it out: ask (one message), agent (works on the directory) or chain:NAME (a WrAPI chain)")
	c.Flags().StringVar(&f.steer.Role, "role", "", "WrAPI role prompt for agents and chains: names (coder,reviewer) or text")
	c.Flags().StringVar(&f.steer.Context, "context", "", "WrAPI context prompt for agents and chains: names or text")
	c.Flags().StringVar(&f.steer.System, "system", "", "WrAPI system prompt for agents and chains: names, text, auto or none")
	c.Flags().StringArrayVarP(&f.inputs, "input", "i", nil, "chain input NAME=VALUE (repeatable; VALUE @FILE reads a file)")
	c.Flags().BoolVarP(&f.quiet, "quiet", "q", false, "do not print agent and chain progress")
	f.limits.add(c)
	_ = c.RegisterFlagCompletionFunc("skill", a.completeSkills)
	_ = c.RegisterFlagCompletionFunc("runner", a.completeRunners)
	_ = c.RegisterFlagCompletionFunc("role", a.completePrompts("role/"))
	_ = c.RegisterFlagCompletionFunc("context", a.completePrompts("context/"))
	_ = c.RegisterFlagCompletionFunc("system", a.completePrompts("system/"))
}

// limitFlags bound an agent run. On the command line 0 means no limit, as
// in WrAPI; not giving the flag means the default.
type limitFlags struct {
	steps int
	time  time.Duration
	cmd   *cobra.Command
}

func (l *limitFlags) add(c *cobra.Command) {
	l.cmd = c
	c.Flags().IntVar(&l.steps, "steps", 0, "agent: stop after this many replies (0: no limit, and no time limit unless --max-time is set; default: WrAPI's 30)")
	c.Flags().DurationVar(&l.time, "max-time", 0, "agent: time limit such as 2h (0: no limit; default: WrAPI's 30m)")
}

// get returns the limits as engine.Job and provider.AgentSpec take them.
func (l *limitFlags) get() (int, time.Duration, error) {
	if l.steps < 0 || l.time < 0 {
		return 0, 0, fmt.Errorf("--steps and --max-time must not be negative")
	}
	steps, d := l.steps, l.time
	set := func(name string) bool { return l.cmd != nil && l.cmd.Flags().Changed(name) }
	if set("steps") && steps == 0 {
		steps = provider.Unlimited
		if !set("max-time") { // -steps 0 would still end after 30 minutes
			d = provider.Unlimited
		}
	}
	if set("max-time") && d == 0 {
		d = provider.Unlimited
	}
	return steps, d, nil
}

func (a *app) recipeCmd(r recipe.Recipe) *cobra.Command {
	var f runFlags
	use := r.Name + " [TARGET]"
	switch r.Question {
	case "required":
		use = r.Name + " TARGET QUESTION…"
	case "optional":
		use = r.Name + " [TARGET] [NOTES…]"
	}
	short := i18n.T(r.Summary)
	c := &cobra.Command{
		Use:     use,
		Short:   short,
		GroupID: string(r.Group),
		Long: short + `

TARGET is a directory, a file or a program on PATH (default: .).
QUESTION/NOTES are joined into one text; "-" reads it from stdin.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if r.Question == "required" && len(args) < 2 {
				return fmt.Errorf("%s needs TARGET and QUESTION (try: interlace %s . \"…\")", r.Name, r.Name)
			}
			if r.Question == "" && len(args) > 1 {
				return fmt.Errorf("%s takes only TARGET", r.Name)
			}
			return nil
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return nil, cobra.ShellCompDirectiveDefault
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			job, err := jobFrom(r.Name, args, f)
			if err != nil {
				return err
			}
			return a.run(cmd, job, f)
		},
	}
	a.addRunFlags(c, &f)
	return c
}

func jobFrom(name string, args []string, f runFlags) (engine.Job, error) {
	j := engine.Job{Recipe: name, Input: ".", Skills: f.skills, NoSkills: f.noSkills, Session: f.session, Save: f.save,
		Runner: f.runner, Steering: f.steer}
	in, err := parseInputs(f.inputs)
	if err != nil {
		return j, err
	}
	if j.Steps, j.AgentTime, err = f.limits.get(); err != nil {
		return j, err
	}
	j.Inputs = in
	if len(args) > 0 {
		j.Input = args[0]
	}
	if len(args) > 1 {
		q := strings.Join(args[1:], " ")
		if q == "-" {
			data, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				return j, err
			}
			q = string(data)
		}
		j.Question = strings.TrimSpace(q)
	}
	return j, nil
}

func (a *app) run(cmd *cobra.Command, j engine.Job, f runFlags) error {
	e, err := a.engine()
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	pl, err := e.Plan(ctx, j)
	if err != nil {
		return err
	}
	if f.dry {
		return a.printPlan(pl)
	}
	errSt := a.styles(os.Stderr)
	tty := term.IsTerminal(os.Stderr.Fd())
	if pl.Note != "" {
		fmt.Fprintln(os.Stderr, errSt.Danger.Render("note:"), pl.Note)
	}
	if tty && !a.json {
		verb := "asking"
		if pl.Runner != recipe.RunAsk {
			verb = "running " + pl.Runner + " on"
		}
		fmt.Fprintf(os.Stderr, "%s %s %s\n", errSt.Muted.Render(verb), errSt.Accent.Render(e.Provider.Name()),
			errSt.Muted.Render(fmt.Sprintf("· %s · %d chars · skills: %s", pl.Target.Summary(), pl.Prompt.Chars, orNone(pl.Prompt.Skills))))
	}
	if !f.quiet && pl.Runner != recipe.RunAsk {
		pl.Job.OnEvent = printEvent(errSt)
	}
	start := time.Now()
	res, runErr := e.Execute(ctx, pl)
	if runErr != nil && res.Answer.Text == "" {
		return runErr
	}
	if a.json {
		if err := a.printJSON(res); err != nil {
			return err
		}
		return runErr
	}
	if f.output != "" {
		if err := os.WriteFile(f.output, []byte(strings.TrimRight(res.Answer.Text, "\n")+"\n"), 0o644); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, errSt.Muted.Render("wrote"), errSt.Accent.Render(f.output))
	} else {
		st := a.styles(os.Stdout)
		if f.raw {
			st.Color = false
		}
		fmt.Print(st.Markdown(res.Answer.Text, ui_width()))
		if !strings.HasSuffix(res.Answer.Text, "\n") && !st.Color {
			fmt.Println()
		}
	}
	if tty {
		meta := []string{}
		if d := res.Answer.Driver + res.Answer.Model; d != "" {
			meta = append(meta, d)
		}
		meta = append(meta, time.Since(start).Round(100*time.Millisecond).String())
		if res.Answer.Partial {
			meta = append(meta, errSt.Danger.Render("partial"))
		}
		for _, s := range res.Answer.Sources {
			meta = append(meta, s.URL)
		}
		fmt.Fprintln(os.Stderr, errSt.Muted.Render("— "+strings.Join(meta, " · ")))
	}
	if res.Saved != nil {
		fmt.Fprintln(os.Stderr, errSt.Muted.Render("saved "+wikiPath(e.Wiki, *res.Saved)))
	}
	return runErr
}

// wikiPath is the on-disk path of a stored page when the store is local.
func wikiPath(s wiki.Store, en wiki.Entry) string {
	if fs, ok := s.(*wiki.FS); ok {
		return fs.Path(en.File)
	}
	return en.File
}

func (a *app) printPlan(pl engine.Plan) error {
	if a.json {
		return a.printJSON(pl)
	}
	st := a.styles(os.Stdout)
	md := fmt.Sprintf("# Role\n\n%s\n\n# Context\n\n%s\n\n# Task\n\n%s\n\n---\n%d chars · skills: %s · docs: %s",
		pl.Prompt.Role, pl.Prompt.Context, pl.Prompt.Task, pl.Prompt.Chars, orNone(pl.Prompt.Skills), orNone(pl.Prompt.Docs))
	if st.Color {
		fmt.Print(st.Markdown(md, ui_width()))
		return nil
	}
	fmt.Println(md)
	return nil
}

func (a *app) composeCmd() *cobra.Command {
	var f runFlags
	c := &cobra.Command{
		Use:   "compose RECIPE [TARGET] [QUESTION…]",
		Short: i18n.T("Show the request a recipe would send (same as RECIPE --dry-run)"),
		Args:  cobra.MinimumNArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return recipe.Names(), cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveDefault
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			j, err := jobFrom(args[0], args[1:], f)
			if err != nil {
				return err
			}
			f.dry = true
			return a.run(cmd, j, f)
		},
	}
	a.addRunFlags(c, &f)
	return c
}

func orNone(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, ", ")
}

func ui_width() int {
	if w, _, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
		return w
	}
	return 100
}
