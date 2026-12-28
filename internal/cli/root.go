// Package cli is the command-line front end. Every command goes through
// engine.Engine; recipe commands are generated from the recipe registry.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/policy"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/tui"
	"github.com/Szmelc-INC/Interlace/internal/ui"
)

type app struct {
	version  string
	cfgPath  string
	prov     string
	url      string
	driver   string
	model    string
	pol      string
	maxChars int
	timeout  int
	json     bool
	noColor  bool
	warned   bool
}

// Execute runs the CLI and returns the process exit code.
func Execute(version string) int {
	a := &app{version: version}
	a.initLocale()
	root := a.root()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := root.ExecuteContext(ctx); err != nil {
		st := a.styles(os.Stderr)
		fmt.Fprintln(os.Stderr, st.Danger.Render("error:"), err)
		return 1
	}
	return 0
}

func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:   "interlace",
		Short: i18n.T("Universal agentic interface layer: teach any AI any software"),
		Long: `Interlace points an AI (WrAPI by default, or any OpenAI-compatible backend)
at anything — a project, a file, a program on PATH — and helps you understand,
use, document and develop it. It detects the target, picks matching skills
(Agent Skills SKILL.md), composes a compact context and asks the provider.

Run without arguments in a terminal to open the TUI.`,
		Example: `  interlace ask . "how is this project built?"
  interlace explain ~/Projects/foo
  interlace tldr rsync -o rsync.md
  interlace skill wrapi --driver pool
  interlace inspect . --json`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       a.version,
		RunE: func(cmd *cobra.Command, args []string) error {
			if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
				return a.runTUI(cmd.Context(), ".")
			}
			return cmd.Help()
		},
	}
	pf := root.PersistentFlags()
	pf.StringVar(&a.cfgPath, "config", "", "config file (default "+config.UserFile()+")")
	pf.StringVarP(&a.prov, "provider", "P", "", "AI provider: "+strings.Join(provider.Names(), ", "))
	pf.StringVar(&a.url, "url", "", "provider base URL")
	pf.StringVarP(&a.driver, "driver", "d", "", "WrAPI driver / site (e.g. google-ai, chatgpt, pool)")
	pf.StringVarP(&a.model, "model", "m", "", "model for OpenAI-compatible providers")
	pf.StringVarP(&a.pol, "policy", "p", "", "permission level: "+strings.Join(policy.Names(), ", "))
	pf.IntVar(&a.maxChars, "max-chars", 0, "context budget in characters")
	pf.IntVar(&a.timeout, "timeout", 0, "provider timeout in seconds")
	pf.BoolVar(&a.json, "json", false, "print JSON")
	pf.BoolVar(&a.noColor, "no-color", false, "disable colors (also NO_COLOR)")

	_ = root.RegisterFlagCompletionFunc("provider", fixed(provider.Names()...))
	_ = root.RegisterFlagCompletionFunc("policy", fixed(policy.Names()...))
	_ = root.RegisterFlagCompletionFunc("driver", a.completeDrivers)

	root.AddGroup(
		&cobra.Group{ID: string(recipe.Read), Title: i18n.T("Read (input-reading: reads and processes):")},
		&cobra.Group{ID: string(recipe.Write), Title: i18n.T("Write (output-writing: produces or stores):")},
		&cobra.Group{ID: string(recipe.Exec), Title: i18n.T("Exec (managing-execution: runs and manages):")})
	for _, r := range recipe.All() {
		root.AddCommand(a.recipeCmd(r))
	}
	for g, cs := range map[recipe.Group][]*cobra.Command{
		recipe.Read:  {a.docCmd(), a.inspectCmd(), a.composeCmd(), a.skillsCmd(), a.recipesCmd(), a.pagesCmd(), a.historyCmd(), a.promptsCmd()},
		recipe.Write: {a.deepCmd()},
		recipe.Exec:  {a.chainCmd(), a.driversCmd(), a.integrationsCmd(), a.configCmd(), a.envCmd(), a.localesCmd(), a.versionCmd(), a.tuiCmd()},
	} {
		for _, c := range cs {
			c.GroupID = string(g)
			root.AddCommand(c)
		}
	}
	root.SetCompletionCommandGroupID(string(recipe.Exec))
	root.SetHelpCommandGroupID(string(recipe.Exec))
	a.styleHelp(root)
	return root
}

// initLocale loads the UI language before commands are built, so help text
// is translated. Flags are not parsed yet: the config file and the
// environment decide. A broken user pack is reported, not fatal.
func (a *app) initLocale() {
	c, _, _ := a.load()
	if err := i18n.Load(i18n.Detect(c.Locale), localeDir()); err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
	}
}

func (a *app) completeRecipes(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	var out []string
	for _, r := range recipe.All() {
		out = append(out, r.Name+"\t"+r.Summary)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// load returns the effective config with flags applied.
func (a *app) load() (config.Config, string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return config.Config{}, "", err
	}
	c, err := config.Load(a.cfgPath, cwd)
	if err != nil {
		return c, cwd, err
	}
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&c.Provider, a.prov)
	set(&c.URL, a.url)
	set(&c.Driver, a.driver)
	set(&c.Model, a.model)
	set(&c.Policy, a.pol)
	if a.maxChars > 0 {
		c.MaxChars = a.maxChars
	}
	if a.timeout > 0 {
		c.TimeoutSec = a.timeout
	}
	return c, cwd, nil
}

func (a *app) engine() (*engine.Engine, error) {
	c, cwd, err := a.load()
	if err != nil {
		return nil, err
	}
	if len(c.Ignored) > 0 && !a.warned {
		a.warned = true
		fmt.Fprintln(os.Stderr, a.styles(os.Stderr).Danger.Render("warning:"),
			i18n.T("ignored from the project file (user config only): %s", strings.Join(c.Ignored, ", ")))
	}
	return engine.New(c, cwd)
}

func (a *app) styles(f *os.File) ui.Styles {
	c, _, _ := a.load()
	return ui.New(c.Theme, ui.ColorEnabled(a.noColor, f))
}

func (a *app) printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func (a *app) runTUI(ctx context.Context, input string) error {
	e, err := a.engine()
	if err != nil {
		return err
	}
	tui.ConfigFile = a.cfgPath
	return tui.Run(ctx, e, input)
}

func fixed(vals ...string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return vals, cobra.ShellCompDirectiveNoFileComp
	}
}

func (a *app) completeDrivers(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	e, err := a.engine()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	ds, err := e.Provider.Drivers(cmd.Context())
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	out := []string{"pool"}
	for _, d := range ds {
		out = append(out, d.ID+"\t"+d.Label)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// styleHelp colors headings in help output when color is on.
func (a *app) styleHelp(root *cobra.Command) {
	cobra.AddTemplateFunc("head", func(s string) string {
		s = i18n.T(s)
		if !ui.ColorEnabled(a.noColor || hasFlag("--no-color"), os.Stdout) {
			return s
		}
		return a.styles(os.Stdout).Head.Render(s)
	})
	cobra.AddTemplateFunc("cmdname", func(s string) string {
		if !ui.ColorEnabled(a.noColor || hasFlag("--no-color"), os.Stdout) {
			return s
		}
		return a.styles(os.Stdout).Accent.Render(s)
	})
	tpl := root.UsageTemplate()
	for _, h := range []string{"Usage:", "Aliases:", "Examples:", "Available Commands:", "Additional Commands:", "Flags:", "Global Flags:", "Additional help topics:"} {
		tpl = strings.ReplaceAll(tpl, h, `{{head "`+h+`"}}`)
	}
	tpl = strings.ReplaceAll(tpl, "{{rpad .Name .NamePadding }}", "{{cmdname (rpad .Name .NamePadding) }}")
	tpl = strings.ReplaceAll(tpl, "{{.Title}}", "{{head .Title}}")
	root.SetUsageTemplate(tpl)
}

func hasFlag(name string) bool {
	for _, a := range os.Args[1:] {
		if a == name {
			return true
		}
	}
	return false
}
