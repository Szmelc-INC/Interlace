package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/ui"
)

// parseInputs reads NAME=VALUE pairs; VALUE @FILE reads the file.
func parseInputs(kv []string) (map[string]string, error) {
	if len(kv) == 0 {
		return nil, nil
	}
	out := map[string]string{}
	for _, p := range kv {
		k, v, ok := strings.Cut(p, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("--input %q: want NAME=VALUE", p)
		}
		if f, isFile := strings.CutPrefix(v, "@"); isFile {
			data, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			v = string(data)
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, nil
}

// printEvent shows agent and chain progress on stderr, one line per event.
func printEvent(st ui.Styles) provider.OnEvent {
	return func(e provider.Event) {
		mark := st.Accent.Render("·")
		if !e.OK && (e.Type == "result" || e.Type == "step" || e.Type == "error") {
			mark = st.Danger.Render("✗")
		}
		var what []string
		for _, s := range []string{e.Type, e.Step, e.Tool, e.Arg} {
			if s != "" {
				what = append(what, s)
			}
		}
		line := mark + " " + st.Muted.Render(strings.Join(what, " "))
		if e.Text != "" && e.Type != "done" {
			line += " " + trunc(e.Text, max(20, ui_width()-lenRunes(strings.Join(what, " "))-6))
		}
		fmt.Fprintln(os.Stderr, line)
	}
}

func lenRunes(s string) int { return len([]rune(s)) }

func (a *app) chainCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "chain",
		Short: i18n.T("List, show and run WrAPI operation chains on a target"),
		Long: i18n.T(`List, show and run WrAPI operation chains.

A chain is a Markdown template of steps that web AIs carry out (council,
critique, build, …; see "wrapi chain --help"). "chain run" sends the
question together with the composed context of TARGET as the chain input;
under policy write the chain may change files in TARGET. Any recipe can use
a chain too: interlace explain . --runner chain:council`),
		Example: `  interlace chain
  interlace chain show council
  interlace chain run council . "is this design sound?"
  interlace chain run critique README.md -i goal="clear for new users"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return a.listChains(cmd) },
	}
	var f runFlags
	run := &cobra.Command{
		Use:   "run NAME[+NAME] [TARGET] [INPUT…]",
		Short: i18n.T("Run a chain (or a pipe of chains) on a target"),
		Args:  cobra.MinimumNArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return a.chainNames(cmd), cobra.ShellCompDirectiveNoFileComp
			}
			if len(args) == 1 {
				return nil, cobra.ShellCompDirectiveDefault
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "ask"
			if len(args) < 3 {
				name = "explain"
			}
			j, err := jobFrom(name, args[1:], f)
			if err != nil {
				return err
			}
			j.Runner = recipe.RunChain + args[0]
			return a.run(cmd, j, f)
		},
	}
	a.addRunFlags(run, &f)
	_ = run.Flags().MarkHidden("runner")
	c.AddCommand(&cobra.Command{
		Use: "list", Short: i18n.T("List installed chains"), Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return a.listChains(cmd) },
	}, &cobra.Command{
		Use: "show NAME", Short: i18n.T("Print a chain template"), Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			return a.chainNames(cmd), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ch, err := a.chainer()
			if err != nil {
				return err
			}
			txt, err := ch.ShowChain(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			fmt.Print(a.styles(os.Stdout).Markdown(txt, ui_width()))
			return nil
		},
	}, run)
	return c
}

func (a *app) chainer() (provider.Chainer, error) {
	e, err := a.engine()
	if err != nil {
		return nil, err
	}
	ch, ok := e.Provider.(provider.Chainer)
	if !ok {
		return nil, fmt.Errorf("provider %s has no chains (use --provider wrapi)", e.Provider.Name())
	}
	return ch, nil
}

func (a *app) listChains(cmd *cobra.Command) error {
	ch, err := a.chainer()
	if err != nil {
		return err
	}
	cs, err := ch.Chains(cmd.Context())
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(cs)
	}
	var rows [][]string
	for _, c := range cs {
		var in []string
		for _, i := range c.Inputs {
			n := i.Name
			if !i.Required {
				n = "[" + n + "]"
			}
			in = append(in, n)
		}
		rows = append(rows, []string{c.Name, strings.Join(in, " "), trunc(c.About, 60), c.Source})
	}
	a.styles(os.Stdout).Table(os.Stdout, []string{"CHAIN", "INPUTS", "ABOUT", "SOURCE"}, rows)
	return nil
}

func (a *app) chainNames(cmd *cobra.Command) []string {
	ch, err := a.chainer()
	if err != nil {
		return nil
	}
	cs, _ := ch.Chains(cmd.Context())
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Name+"\t"+c.About)
	}
	return out
}

func (a *app) promptsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "prompts [NAME]",
		Short: i18n.T("List or print WrAPI prompts (system, role, context, task) for --role, --context, --system"),
		Example: `  interlace prompts
  interlace prompts role/coder
  interlace agent . "add tests" --role coder --context linux`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, tc string) ([]string, cobra.ShellCompDirective) {
			return a.completePrompts("")(cmd, args, tc)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			pr, ok := e.Provider.(provider.Prompter)
			if !ok {
				return fmt.Errorf("provider %s has no prompts (use --provider wrapi)", e.Provider.Name())
			}
			if len(args) == 1 {
				txt, err := pr.ShowPrompt(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if a.json {
					return a.printJSON(map[string]string{"name": args[0], "text": txt})
				}
				fmt.Print(a.styles(os.Stdout).Markdown(txt, ui_width()))
				return nil
			}
			ps, err := pr.Prompts(cmd.Context())
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(ps)
			}
			var rows [][]string
			for _, p := range ps {
				rows = append(rows, []string{p.Name, trunc(p.About, 64), p.Source})
			}
			a.styles(os.Stdout).Table(os.Stdout, []string{"PROMPT", "ABOUT", "SOURCE"}, rows)
			return nil
		},
	}
}

// completePrompts completes WrAPI prompt names; for --role and friends the
// kind prefix (role/) is stripped, as WrAPI accepts bare names there.
func (a *app) completePrompts(kind string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		e, err := a.engine()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		pr, ok := e.Provider.(provider.Prompter)
		if !ok {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		ps, _ := pr.Prompts(cmd.Context())
		var out []string
		for _, p := range ps {
			if n, ok := strings.CutPrefix(p.Name, kind); ok {
				out = append(out, n+"\t"+p.About)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

func (a *app) completeRunners(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	out := []string{recipe.RunAsk + "\tone message", recipe.RunAgent + "\tan agent works on the directory"}
	for _, n := range a.chainNames(cmd) {
		out = append(out, recipe.RunChain+n)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}
