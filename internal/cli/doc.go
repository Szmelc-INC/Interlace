package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/library"
	"github.com/Szmelc-INC/Interlace/internal/ui"
)

func (a *app) docCmd() *cobra.Command {
	var (
		only           []string
		all, online    bool
		sources, plain bool
		out            string
	)
	c := &cobra.Command{
		Use:     "doc NAME...",
		Aliases: []string{"read"},
		Short:   i18n.T("Read existing documentation: tldr, man, info, cheat.sh, Arch wiki"),
		Long: `Look NAME up in every documentation reader and print what exists, no AI
involved: tldr pages, man pages, GNU info manuals, cheat.sh and the Arch wiki.
(The man and tldr commands are different: they ask the AI to write new pages.)

Local readers are tried first; the online ones (cheat.sh, Arch wiki, tldr
without a local cache) only with --online, --source, or when nothing local has
the page. Fetched pages are cached; INTERLACE_OFFLINE=1 serves the cache only.
The first hit is printed; --all prints every hit. Several words are joined
with "-" (git commit → git-commit). Man sections: "ls(1)" or "1 ls".`,
		Example: `  interlace doc tar
  interlace doc tar --all
  interlace read -s man,info tar
  interlace doc -s archwiki "Archiving and compression"
  interlace doc -s cheat tar
  interlace doc --sources`,
		Args: func(cmd *cobra.Command, args []string) error {
			if sources {
				return cobra.NoArgs(cmd, args)
			}
			return cobra.MinimumNArgs(1)(cmd, args)
		},
		ValidArgsFunction: completeDocNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := a.engine()
			if err != nil {
				return err
			}
			srcs := library.Sources(e)
			if sources {
				return a.printReaders(srcs)
			}
			name := docName(args, only)
			if len(only) == 0 && strings.HasSuffix(name, ")") {
				only = []string{"man"} // a man section was asked for
			}
			ctx := library.WithWidth(cmd.Context(), min(100, max(40, ui.Width(os.Stdout)-4)))
			hits, errs := library.Lookup(ctx, srcs, name, library.LookupOptions{Only: only, Online: online})
			est := a.styles(os.Stderr)
			for _, err := range errs {
				fmt.Fprintln(os.Stderr, est.Danger.Render("warning:"), err)
			}
			if len(hits) == 0 {
				if len(only) > 0 {
					return fmt.Errorf("%s", i18n.T("no documentation found for %q in %s", name, strings.Join(only, ", ")))
				}
				return fmt.Errorf("%s", i18n.T("no documentation found for %q (or ask the AI: interlace explain %s)", name, args[0]))
			}
			rest := hits[1:]
			if all {
				rest = nil
			} else {
				hits = hits[:1]
			}
			if a.json {
				return a.printJSON(hits)
			}
			var b strings.Builder
			for i, h := range hits {
				if i > 0 {
					b.WriteString("\n---\n\n")
				}
				b.WriteString(h.Markdown)
				if !strings.HasSuffix(h.Markdown, "\n") {
					b.WriteString("\n")
				}
			}
			if out != "" {
				if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
					return err
				}
				fmt.Fprintln(os.Stderr, est.Muted.Render(i18n.T("wrote %s", out)))
			} else if !plain && term.IsTerminal(os.Stdout.Fd()) {
				st := a.styles(os.Stdout)
				for i, h := range hits {
					fmt.Println(st.Title.Render(" "+h.Source+" ") + st.Muted.Render(" "+h.Title))
					fmt.Print(st.Markdown(h.Markdown, ui.Width(os.Stdout)))
					if i < len(hits)-1 {
						fmt.Println()
					}
				}
			} else {
				fmt.Print(b.String())
			}
			if len(rest) > 0 {
				var ids []string
				for _, h := range rest {
					ids = append(ids, h.Source)
				}
				fmt.Fprintln(os.Stderr, est.Muted.Render(i18n.T("from %s; also in: %s (--all, or -s %s)", hits[0].Source, strings.Join(ids, ", "), ids[0])))
			}
			return nil
		},
	}
	f := c.Flags()
	f.StringSliceVarP(&only, "source", "s", nil, "readers to ask, in order: "+strings.Join(library.DocOrder, ", "))
	f.BoolVarP(&all, "all", "a", false, "print every hit, not only the first")
	f.BoolVar(&online, "online", false, "also ask the online readers when a local one has the page")
	f.BoolVar(&sources, "sources", false, "list the readers, whether they are ready and how to get them")
	f.BoolVar(&plain, "raw", false, "print Markdown, never render it")
	f.StringVarP(&out, "output", "o", "", "write the Markdown to a file")
	_ = c.RegisterFlagCompletionFunc("source", completeReaders)
	return c
}

// docName joins NAME words: "1 ls" is a man section, the Arch wiki keeps
// spaces in titles, everything else is joined with "-" (git-commit).
func docName(args, only []string) string {
	if len(args) == 2 && args[0] != "" && args[0][0] >= '0' && args[0][0] <= '9' {
		return args[1] + "(" + args[0] + ")"
	}
	if slicesHasSpaceTitles(only) {
		return strings.Join(args, " ")
	}
	return strings.Join(args, "-")
}

// slicesHasSpaceTitles: the Arch wiki uses titles with spaces, so a
// multi-word NAME asked only of it keeps them.
func slicesHasSpaceTitles(only []string) bool {
	return len(only) == 1 && only[0] == "archwiki"
}

func (a *app) printReaders(srcs []library.Source) error {
	ready := map[string]library.Source{}
	for _, l := range library.Lookers(srcs) {
		ready[l.ID()] = l
	}
	type row struct {
		library.Reader
		Ready bool `json:"ready"`
	}
	var rows []row
	known := map[string]bool{}
	for _, r := range library.Readers {
		known[r.ID] = true
		_, ok := ready[r.ID]
		rows = append(rows, row{r, ok})
	}
	for _, l := range library.Lookers(srcs) { // plugged-in readers without a Readers entry
		if !known[l.ID()] {
			rows = append(rows, row{library.Reader{ID: l.ID(), Needs: l.Title(), Install: "-"}, true})
		}
	}
	if a.json {
		return a.printJSON(rows)
	}
	st := a.styles(os.Stdout)
	var t [][]string
	for _, r := range rows {
		status := st.Accent.Render(i18n.T("ready"))
		if !r.Ready {
			status = st.Danger.Render(i18n.T("missing"))
		} else if r.Online {
			status = st.Accent.Render(i18n.T("ready")) + st.Muted.Render(" (online)")
		}
		t = append(t, []string{r.ID, status, r.Needs, r.Install})
	}
	st.Table(os.Stdout, []string{"READER", "STATUS", "NEEDS", "HOW TO GET"}, t)
	return nil
}

func completeReaders(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	var out []string
	for _, r := range library.Readers {
		out = append(out, r.ID+"\t"+r.Needs)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// completeDocNames offers the tldr page names (a fast directory read);
// man and info names are too many and too slow to list on every TAB.
func completeDocNames(_ *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	dir := library.TldrDir()
	if len(args) > 0 || dir == "" {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range []string{"common", "linux", "osx", "windows"} {
		ents, _ := os.ReadDir(dir + string(os.PathSeparator) + p)
		for _, e := range ents {
			n, ok := strings.CutSuffix(e.Name(), ".md")
			if ok && !seen[n] && strings.HasPrefix(n, prefix) {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}
