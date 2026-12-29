package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/pipeline"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

func (a *app) deepCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "deep",
		Short: i18n.T("Long unattended jobs: write every kind of documentation, translate whole catalogs"),
		Long: `Long unattended jobs. Interlace gathers the inputs and checks the results
itself; the AI is asked again, with the reasons, until every check passes or
two rounds in a row bring no progress. Work in progress is kept, so running
the same command again goes on where the last run ended.`,
		Args: cobra.NoArgs,
	}
	c.AddCommand(a.deepDocsCmd(), a.deepLocalesCmd())
	return c
}

func (a *app) deepDocsCmd() *cobra.Command {
	var (
		j      pipeline.DocsJob
		quiet  bool
		limits limitFlags
	)
	c := &cobra.Command{
		Use:   "docs TOPIC [NOTES...]",
		Short: i18n.T("Read everything about a topic, then write man, tldr, cheat sheet, wtf and wiki pages"),
		Long: `Read everything about TOPIC (tldr, man, info, cheat.sh, the Arch wiki, the
documents of a project) and let a WrAPI agent write documentation from it in
every format, optionally translated.

TOPIC is a directory, a file, a program on PATH or any name the documentation
readers know (see: interlace doc --sources). The sources are sent to the AI.

Every page is checked: its structure, man pages also by groff when it is
installed, and options that no source mentions are reported. The agent edits
files in the workspace only and runs no commands, whatever the policy. It has
no reply or time limit unless --steps or --max-time set one. Providers without
agents are asked page by page, with sources cut to --max-chars.`,
		Example: `  interlace deep docs rsync -o docs
  interlace deep docs . --format man,tldr --lang pl,de -o docs
  interlace deep docs btrfs --research --save "focus on snapshots"
  interlace deep docs rsync --dry-run`,
		Args: cobra.MinimumNArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			names, _ := completeDocNames(cmd, args, prefix)
			return names, cobra.ShellCompDirectiveDefault
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			if j.Steps, j.Time, err = limits.get(); err != nil {
				return err
			}
			if !cmd.Flags().Changed("steps") {
				j.Steps = provider.Unlimited
			}
			if !cmd.Flags().Changed("max-time") {
				j.Time = provider.Unlimited
			}
			j.Topic, j.Notes = args[0], strings.Join(args[1:], " ")
			if !quiet {
				j.OnEvent = printEvent(a.styles(os.Stderr))
			}
			rep, err := pipeline.Docs(cmd.Context(), e, j)
			return a.report(rep, rep.Summary(), rep.Dir, len(rep.Pages) > 0, err, rep.Skipped)
		},
	}
	f := c.Flags()
	j.Flags(f)
	f.BoolVarP(&quiet, "quiet", "q", false, "do not print progress")
	limits.add(c)
	f.Lookup("steps").Usage = "stop each agent run after this many replies (default 0: no limit)"
	f.Lookup("max-time").Usage = "time limit of each agent run, such as 2h (default 0: no limit)"
	_ = c.RegisterFlagCompletionFunc("section", fixed("1", "2", "3", "4", "5", "6", "7", "8"))
	_ = c.RegisterFlagCompletionFunc("format", fixed(pipeline.FormatIDs()...))
	_ = c.RegisterFlagCompletionFunc("lang", fixed(append([]string{"all"}, pipeline.CommonLanguages...)...))
	_ = c.MarkFlagDirname("output")
	return c
}

func (a *app) deepLocalesCmd() *cobra.Command {
	var (
		j     pipeline.LocalesJob
		quiet bool
	)
	c := &cobra.Command{
		Use:   "locales FILE --to LANG[,LANG...] [NOTES...]",
		Short: i18n.T("Translate a whole message catalog (JSON, YAML, gettext, Fluent) into other languages"),
		Long: `Translate every string of a message catalog into <lang>.EXT files of the same
format: JSON and YAML (objects and lists of strings, nested as deep as you
like; also Rails style with the language as the only top key), gettext (.po,
.pot, with the plural forms of the language) and Fluent (.ftl).

Only strings a language does not have yet are translated; existing
translations are never changed, and fuzzy ones or lists that do not match the
original are reported. A translation counts only with the same format verbs
(%s, %[1]d, %(name)s) and {placeholders} as the original. Comments in the
catalog go to the AI as hints, NOTES tell it about terminology or tone.

The files go to -o DIR (or a path such as locales/{lang}/app.ftl), else to the
workspace. They are saved after every message to the AI. Keys of an existing
file keep their order and new ones go where the original has them.`,
		Example: `  interlace deep locales locales/en.json --to pl,de -o locales
  interlace deep locales po/app.pot --to pl -o po
  interlace deep locales locales/en/app.ftl --to de -o 'locales/{lang}/app.ftl'
  interlace deep locales en.json --to all "address the user informally"
  interlace deep locales internal/i18n/locales/pl.json --keys --to de -o internal/i18n/locales`,
		Args: cobra.MinimumNArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return pipeline.CatalogExts(), cobra.ShellCompDirectiveFilterFileExt
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			j.File, j.Notes = args[0], strings.Join(args[1:], " ")
			if !quiet {
				j.OnEvent = printEvent(a.styles(os.Stderr))
			}
			rep, err := pipeline.Locales(cmd.Context(), e, j)
			return a.report(rep, rep.Summary(), rep.Dir, len(rep.Locales) > 0, err, nil)
		},
	}
	f := c.Flags()
	j.Flags(f)
	f.BoolVarP(&quiet, "quiet", "q", false, "do not print progress")
	_ = c.MarkFlagRequired("to")
	_ = c.RegisterFlagCompletionFunc("to", fixed(append([]string{"all"}, pipeline.CommonLanguages...)...))
	_ = c.MarkFlagDirname("output")
	return c
}

// report prints the outcome of a deep job, also of an unfinished one.
func (a *app) report(rep any, summary, dir string, some bool, err error, skipped []string) error {
	if err != nil && !some {
		return err
	}
	if a.json {
		return errors.Join(a.printJSON(rep), err)
	}
	fmt.Print(a.styles(os.Stdout).Markdown(summary, ui_width()))
	st := a.styles(os.Stderr)
	for _, s := range skipped {
		fmt.Fprintln(os.Stderr, st.Danger.Render("kept:"), i18n.T("%s exists and differs (--force replaces it)", s))
	}
	fmt.Fprintln(os.Stderr, st.Muted.Render(i18n.T("workspace %s", dir)))
	return err
}
