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
	f.StringVar(&j.Name, "name", "", "name of the subject in titles and file names (default: that of TOPIC)")
	f.StringSliceVarP(&j.Formats, "format", "f", nil, "formats to write: "+strings.Join(pipeline.FormatIDs(), ", ")+" (default all)")
	f.StringSliceVarP(&j.Langs, "lang", "l", nil, "also translate every page into these languages: codes, or all for the common ones")
	f.StringArrayVar(&j.Sources, "source", nil, "also read this file (repeatable)")
	f.BoolVar(&j.Research, "research", false, "also research the topic on the web first (WrAPI chain research)")
	f.StringVarP(&j.Out, "output", "o", "", "copy finished pages into DIR")
	f.BoolVar(&j.Force, "force", false, "replace files in the output directory that differ")
	f.BoolVar(&j.Fresh, "fresh", false, "write everything again instead of going on (old pages are kept as .old)")
	f.BoolVar(&j.Save, "save", false, "also store finished pages in the local wiki (see: interlace pages)")
	f.BoolVarP(&j.Plan, "dry-run", "n", false, "show the sources and what is left to do without asking the AI")
	f.BoolVarP(&quiet, "quiet", "q", false, "do not print progress")
	limits.add(c)
	f.Lookup("steps").Usage = "stop each agent run after this many replies (default 0: no limit)"
	f.Lookup("max-time").Usage = "time limit of each agent run, such as 2h (default 0: no limit)"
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
		Use:   "locales FILE.json --to LANG[,LANG...] [NOTES...]",
		Short: i18n.T("Translate a whole JSON message catalog into other languages"),
		Long: `Translate every string of a JSON message catalog (an object of strings, nested
or flat) into <lang>.json files. Only strings a language does not have yet are
translated; existing translations are never changed. A translation counts only
with the same format verbs (%s, %[1]d) and {placeholders} as the original.

NOTES tell the AI about terminology or tone. The files go to -o DIR, else to
the workspace. They are saved after every
message to the AI, with sorted keys and an indentation of two spaces. Lists and
other values that are not strings are copied as they are.`,
		Example: `  interlace deep locales locales/en.json --to pl,de -o locales
  interlace deep locales en.json --to all "address the user informally"
  interlace deep locales internal/i18n/locales/pl.json --keys --to de -o internal/i18n/locales`,
		Args: cobra.MinimumNArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return []string{"json"}, cobra.ShellCompDirectiveFilterFileExt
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
	f.StringSliceVarP(&j.Langs, "to", "t", nil, "languages: codes such as pl,de,pt_BR, or all for the common ones")
	f.BoolVar(&j.Keys, "keys", false, "translate the keys, for catalogs whose keys are the original texts")
	f.StringVarP(&j.Out, "output", "o", "", "directory of the <lang>.json files; missing strings are added to existing ones")
	f.IntVar(&j.Chunk, "chunk", 0, "strings per message to the AI (default 40)")
	f.BoolVarP(&j.Plan, "dry-run", "n", false, "count what is missing without asking the AI")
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
