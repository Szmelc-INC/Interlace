package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/history"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
)

// localeDir holds user locale packs (<lang>.json).
func localeDir() string { return filepath.Join(config.Dir(), "locales") }

func (a *app) historyCmd() *cobra.Command {
	var f history.Filter
	c := &cobra.Command{
		Use:   "history [ID]",
		Short: i18n.T("List past jobs or print one (questions, answers, errors)"),
		Long: i18n.T(`List past jobs or print one.

Every job that reached a provider is recorded in the history file (see
"interlace history path"), whichever provider answered. ID may be a unique
prefix. Turn recording off with history=false in the config or
INTERLACE_HISTORY=0.`),
		Example: `  interlace history
  interlace history -n 5 --recipe tldr
  interlace history -q rsync --failed
  interlace history 20261216-1015
  interlace history --json | jq '.[0].answer'`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeHistory,
		RunE: func(cmd *cobra.Command, args []string) error {
			s := history.Open(config.HistoryFile())
			if len(args) == 1 {
				r, err := s.Get(args[0])
				if err != nil {
					return err
				}
				return a.printRecord(r)
			}
			rs, err := s.List(f)
			if err != nil {
				return err
			}
			if a.json {
				if rs == nil {
					rs = []history.Record{}
				}
				return a.printJSON(rs)
			}
			st := a.styles(os.Stdout)
			if len(rs) == 0 {
				msg := i18n.T("no history yet")
				if c, _, _ := a.load(); !c.History {
					msg = i18n.T("history is off (config history=false)")
				}
				fmt.Println(st.Muted.Render(msg))
				return nil
			}
			var rows [][]string
			for _, r := range rs {
				status := "ok"
				if !r.OK() {
					status = "error"
				}
				rows = append(rows, []string{r.ID, r.Time.Local().Format("01-02 15:04"), r.Recipe, trunc(r.Target, 16),
					trunc(r.Title(), 48), status})
			}
			st.Table(os.Stdout, []string{"ID", "TIME", "RECIPE", "TARGET", "QUESTION", "STATUS"}, rows)
			return nil
		},
	}
	c.Flags().IntVarP(&f.Limit, "limit", "n", 30, "show the newest N jobs (0: all)")
	c.Flags().StringVar(&f.Recipe, "recipe", "", "only this recipe")
	c.Flags().StringVar(&f.Target, "target", "", "only targets containing this text")
	c.Flags().StringVarP(&f.Query, "query", "q", "", "only jobs whose question or answer contains this text")
	c.Flags().BoolVar(&f.Failed, "failed", false, "only failed jobs")
	_ = c.RegisterFlagCompletionFunc("recipe", a.completeRecipes)
	c.AddCommand(&cobra.Command{
		Use:   "path",
		Short: i18n.T("Print the history file path"),
		Args:  cobra.NoArgs,
		Run:   func(*cobra.Command, []string) { fmt.Println(config.HistoryFile()) },
	}, &cobra.Command{
		Use:   "clear",
		Short: i18n.T("Delete the whole history"),
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return history.Open(config.HistoryFile()).Clear()
		},
	})
	return c
}

func (a *app) printRecord(r history.Record) error {
	if a.json {
		return a.printJSON(r)
	}
	st := a.styles(os.Stderr)
	meta := []string{r.ID, r.Time.Local().Format(time.DateTime), r.Recipe, r.Target}
	if r.Driver != "" {
		meta = append(meta, r.Provider+"/"+r.Driver)
	}
	if r.Elapsed > 0 {
		meta = append(meta, r.Elapsed.Round(100*time.Millisecond).String())
	}
	fmt.Fprintln(os.Stderr, st.Muted.Render("— "+strings.Join(meta, " · ")))
	if r.Question != "" {
		fmt.Fprintln(os.Stderr, st.Accent.Render("› ")+r.Question)
	}
	if !r.OK() {
		fmt.Fprintln(os.Stderr, st.Danger.Render("error:"), r.Error)
	}
	if r.Answer != "" {
		fmt.Print(a.styles(os.Stdout).Markdown(r.Answer, ui_width()))
	}
	return nil
}

func completeHistory(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	rs, _ := history.Open(config.HistoryFile()).List(history.Filter{Limit: 50})
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.ID+"\t"+trunc(r.Recipe+": "+r.Title(), 60))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func (a *app) envCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "env",
		Short: i18n.T("List the environment variables Interlace reads and their values"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			type row struct {
				Name  string `json:"name"`
				Key   string `json:"key,omitempty"`
				Value string `json:"value"`
				Set   bool   `json:"set"`
				Desc  string `json:"desc"`
			}
			var rows []row
			for _, e := range config.EnvVars {
				v, ok := os.LookupEnv(e.Name)
				if strings.Contains(e.Name, "TOKEN") && v != "" {
					v = strings.Repeat("*", 8)
				}
				rows = append(rows, row{e.Name, e.Key, v, ok, i18n.T(e.Desc)})
			}
			if a.json {
				return a.printJSON(rows)
			}
			st := a.styles(os.Stdout)
			var t [][]string
			for _, r := range rows {
				v := r.Value
				if !r.Set {
					v = "-"
				}
				t = append(t, []string{r.Name, orDash(r.Key), trunc(v, 28), r.Desc})
			}
			fmt.Println(st.Head.Render(i18n.T("Environment variables")))
			st.Table(os.Stdout, []string{"NAME", "CONFIG KEY", "VALUE", "DESCRIPTION"}, t)
			return nil
		},
	}
}

func (a *app) localesCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "locales",
		Short: i18n.T("List UI language packs (built-in and user)"),
		Long: i18n.T(`List UI language packs.

The language comes from the config key "locale", else INTERLACE_LANG,
LC_ALL, LC_MESSAGES or LANG. A pack is a JSON object mapping English text
to its translation; put your own in the directory "interlace locales path"
prints, named <lang>.json, to add a language or override built-in strings.`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ps := i18n.Available(localeDir())
			if a.json {
				return a.printJSON(map[string]any{"current": i18n.Lang(), "packs": ps})
			}
			st := a.styles(os.Stdout)
			var rows [][]string
			for _, p := range ps {
				cur := ""
				if p.Lang == i18n.Lang() {
					cur = "*"
				}
				rows = append(rows, []string{cur + p.Lang, fmt.Sprint(p.Entries), p.Source})
			}
			fmt.Println(st.Head.Render(i18n.T("Available locale packs")))
			st.Table(os.Stdout, []string{"LANG", "ENTRIES", "SOURCE"}, rows)
			return nil
		},
	}
	c.AddCommand(&cobra.Command{
		Use:   "path",
		Short: i18n.T("Print the user locale pack directory"),
		Args:  cobra.NoArgs,
		Run:   func(*cobra.Command, []string) { fmt.Println(localeDir()) },
	})
	return c
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
