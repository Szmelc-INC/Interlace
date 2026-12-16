package cli

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/skill"
	"github.com/Szmelc-INC/Interlace/internal/wiki"
)

func (a *app) inspectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "inspect [TARGET]",
		Short: i18n.T("Detect what a target is and which skills match"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			in := "."
			if len(args) > 0 {
				in = args[0]
			}
			t, err := e.Inspect(cmd.Context(), in)
			if err != nil {
				return err
			}
			ms, _ := e.Skills.Select(t, nil)
			if a.json {
				type sm struct {
					Name    string   `json:"name"`
					Score   int      `json:"score"`
					Reasons []string `json:"reasons"`
				}
				out := struct {
					Target any  `json:"target"`
					Skills []sm `json:"skills"`
				}{Target: t, Skills: []sm{}}
				for _, m := range ms {
					out.Skills = append(out.Skills, sm{m.Skill.Name, m.Score, m.Reasons})
				}
				return a.printJSON(out)
			}
			st := a.styles(os.Stdout)
			fmt.Println(st.Title.Render(t.Name) + " " + st.Second.Render(t.Summary()))
			rows := [][]string{{"kind", string(t.Kind)}, {"path", t.Path}}
			if t.FileCount > 0 {
				rows = append(rows, []string{"files", strconv.Itoa(t.FileCount)})
			}
			if len(t.Languages) > 0 {
				rows = append(rows, []string{"languages", strings.Join(t.Languages, ", ")})
			}
			if len(t.Markers) > 0 {
				rows = append(rows, []string{"markers", strings.Join(t.Markers, ", ")})
			}
			var docs []string
			for _, d := range t.Docs {
				docs = append(docs, d.Source)
			}
			rows = append(rows, []string{"docs", orNone(docs)})
			for _, n := range t.Notes {
				rows = append(rows, []string{"note", n})
			}
			st.Table(os.Stdout, []string{"FIELD", "VALUE"}, rows)
			fmt.Println()
			var srows [][]string
			for _, m := range ms {
				srows = append(srows, []string{m.Skill.Name, strconv.Itoa(m.Score), strings.Join(m.Reasons, ", ")})
			}
			if len(srows) == 0 {
				fmt.Println(st.Muted.Render("no matching skills"))
				return nil
			}
			st.Table(os.Stdout, []string{"SKILL", "SCORE", "WHY"}, srows)
			return nil
		},
	}
}

func (a *app) skillsCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "skills",
		Aliases: []string{"skill-list"},
		Short:   i18n.T("List skills (built-in, user, project)"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			all := e.Skills.All()
			if a.json {
				return a.printJSON(all)
			}
			st := a.styles(os.Stdout)
			var rows [][]string
			for _, s := range all {
				rows = append(rows, []string{s.Name, s.Layer, trunc(s.Description, 80)})
			}
			st.Table(os.Stdout, []string{"NAME", "LAYER", "DESCRIPTION"}, rows)
			for _, w := range e.Skills.Warnings {
				fmt.Fprintln(os.Stderr, st.Danger.Render("warning:"), w)
			}
			return nil
		},
	}
	show := &cobra.Command{
		Use:               "show NAME",
		Short:             i18n.T("Print a skill as SKILL.md"),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeSkills,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			s, ok := e.Skills.Get(args[0])
			if !ok {
				return fmt.Errorf("no skill named %q", args[0])
			}
			if a.json {
				return a.printJSON(struct {
					skill.Skill
					Body string `json:"body"`
				}{s, s.Body})
			}
			fmt.Print(s.Markdown())
			return nil
		},
	}
	path := &cobra.Command{
		Use:   "path",
		Short: i18n.T("Print the skill directories, lowest precedence first"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, cwd, err := a.load()
			if err != nil {
				return err
			}
			l := c.SkillLayers(cwd)
			fmt.Println("builtin\t(embedded)")
			for _, layer := range []string{"user", "project"} {
				for _, d := range l[layer] {
					fmt.Printf("%s\t%s\n", layer, d)
				}
			}
			return nil
		},
	}
	c.AddCommand(show, path)
	return c
}

func (a *app) completeSkills(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	e, err := a.engine()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	for _, s := range e.Skills.All() {
		out = append(out, s.Name+"\t"+trunc(s.Description, 60))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func (a *app) recipesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "recipes",
		Short: i18n.T("List recipes (what Interlace can do with a target)"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			all := recipe.All()
			if a.json {
				return a.printJSON(all)
			}
			st := a.styles(os.Stdout)
			var rows [][]string
			for _, r := range all {
				state := "ready"
				if !r.Ready {
					state = st.Danger.Render("stub")
				}
				q := r.Question
				if q == "" {
					q = "-"
				}
				rows = append(rows, []string{r.Name, state, r.Needs.String(), string(r.Output), q, r.Summary})
			}
			st.Table(os.Stdout, []string{"RECIPE", "STATE", "POLICY", "OUTPUT", "QUESTION", "SUMMARY"}, rows)
			return nil
		},
	}
}

func (a *app) pagesCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "pages [SLUG [RECIPE]]",
		Short: i18n.T("List or print pages stored in the local wiki"),
		Long: `List or print pages stored in the local wiki.

Without arguments every page is listed; SLUG lists one target's pages;
SLUG RECIPE prints a page. Pages are written by the wiki recipe and by
any recipe run with --save.`,
		Example: `  interlace pages
  interlace pages rsync tldr
  interlace pages --json | jq length`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completePages,
		RunE: func(cmd *cobra.Command, args []string) error {
			w := wiki.Open(engine.WikiDir())
			if len(args) == 2 {
				return a.printPage(w, args[0], strings.TrimSuffix(args[1], ".md"))
			}
			all, err := w.List()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				var sel []wiki.Entry
				for _, e := range all {
					if e.Slug == args[0] {
						sel = append(sel, e)
					}
				}
				if len(sel) == 0 {
					return fmt.Errorf("no wiki pages for %q (see: interlace pages)", args[0])
				}
				all = sel
			}
			if a.json {
				return a.printJSON(all)
			}
			st := a.styles(os.Stdout)
			if len(all) == 0 {
				fmt.Println(st.Muted.Render("no wiki pages yet (try: interlace wiki . or any recipe with --save)"))
				return nil
			}
			var rows [][]string
			for _, e := range all {
				rows = append(rows, []string{e.Slug, e.Recipe, e.Target, e.Updated.Local().Format("2006-01-02 15:04")})
			}
			st.Table(os.Stdout, []string{"SLUG", "RECIPE", "TARGET", "UPDATED"}, rows)
			return nil
		},
	}
	c.AddCommand(&cobra.Command{
		Use:   "path",
		Short: i18n.T("Print the wiki root directory"),
		Args:  cobra.NoArgs,
		Run:   func(*cobra.Command, []string) { fmt.Println(engine.WikiDir()) },
	})
	return c
}

func (a *app) printPage(w *wiki.FS, slug, rec string) error {
	text, e, err := w.Get(slug, rec)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(struct {
			wiki.Entry
			Content string `json:"content"`
		}{e, text})
	}
	st := a.styles(os.Stdout)
	fmt.Print(st.Markdown(text, ui_width()))
	return nil
}

func completePages(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	all, err := wiki.Open(engine.WikiDir()).List()
	if err != nil || len(args) > 1 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	seen := map[string]bool{}
	for _, e := range all {
		switch {
		case len(args) == 0 && !seen[e.Slug]:
			seen[e.Slug] = true
			out = append(out, e.Slug+"\t"+e.Target)
		case len(args) == 1 && e.Slug == args[0]:
			out = append(out, e.Recipe)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func (a *app) driversCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "drivers",
		Short: i18n.T("List the provider's drivers / models"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			ds, err := e.Provider.Drivers(cmd.Context())
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(ds)
			}
			st := a.styles(os.Stdout)
			var rows [][]string
			for _, d := range ds {
				mark := ""
				if d.Default {
					mark = "*"
				}
				rows = append(rows, []string{d.ID, mark, d.Label})
			}
			st.Table(os.Stdout, []string{"DRIVER", "DEFAULT", "LABEL"}, rows)
			return nil
		},
	}
}

func (a *app) configCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "config",
		Short: i18n.T("Print the effective configuration and where it comes from"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := a.load()
			if err != nil {
				return err
			}
			if !a.json {
				st := a.styles(os.Stderr)
				src := c.Sources
				if len(src) == 0 {
					src = []string{"defaults (no config file; create " + config.UserFile() + ")"}
				}
				fmt.Fprintln(os.Stderr, st.Muted.Render("# from: "+strings.Join(src, ", ")))
				if len(c.Ignored) > 0 {
					fmt.Fprintln(os.Stderr, st.Danger.Render("# "+i18n.T("ignored from the project file (user config only): %s", strings.Join(c.Ignored, ", "))))
				}
			}
			return a.printJSON(c.Redacted())
		},
	}
	c.AddCommand(&cobra.Command{
		Use:   "path",
		Short: i18n.T("Print the user config file path"),
		Args:  cobra.NoArgs,
		Run:   func(*cobra.Command, []string) { fmt.Println(config.UserFile()) },
	})
	return c
}

func (a *app) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: i18n.T("Print the version"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.json {
				return a.printJSON(map[string]string{"version": a.version, "go": runtime.Version()})
			}
			fmt.Println("interlace", a.version)
			return nil
		},
	}
}

func (a *app) tuiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tui [TARGET]",
		Short: i18n.T("Open the terminal UI"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := "."
			if len(args) > 0 {
				in = args[0]
			}
			return a.runTUI(cmd.Context(), in)
		},
	}
}

func trunc(s string, n int) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}
