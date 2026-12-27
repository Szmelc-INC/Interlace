package cli

import (
	"fmt"
	"os"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/integration"
	"github.com/Szmelc-INC/Interlace/internal/ui"
)

func (a *app) integrationsCmd() *cobra.Command {
	var details bool
	c := &cobra.Command{
		Use:     "integrations [ID...]",
		Aliases: []string{"integ"},
		Short:   i18n.T("Status of the Szmelc tools Interlace works with (wrapi, szmelc-router, agentic, szmelc, szmelc-code)"),
		Long: `Detect each Szmelc tool on PATH and ask its own CLI, read-only and with a
timeout, what state it is in: wrapi (server, drivers), szmelc-router
(providers, mode), agentic (providers), szmelc (agent toolkit parts) and
szmelc-code (profiles). Nothing reaches upstream services or spends quota.

With IDs or --details every fact and the next commands to run are printed.
See docs/integrations.md for what each tool exposes.`,
		Example: `  interlace integrations
  interlace integrations wrapi agentic
  interlace integrations --details
  interlace integrations --json`,
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return integration.IDs(), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			sts, err := integration.All(cmd.Context(), args...)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(sts)
			}
			if details || len(args) > 0 {
				md := integration.Markdown(sts)
				if term.IsTerminal(os.Stdout.Fd()) {
					fmt.Print(a.styles(os.Stdout).Markdown(md, ui.Width(os.Stdout)))
				} else {
					fmt.Print(md)
				}
				return nil
			}
			st := a.styles(os.Stdout)
			var rows [][]string
			for _, s := range sts {
				state := string(s.State)
				switch s.State {
				case integration.OK:
					state = st.Accent.Render(state)
				case integration.Missing:
					state = st.Muted.Render(state)
				default:
					state = st.Danger.Render(state)
				}
				v := s.Version
				if v == "" {
					v = "-"
				}
				sum := s.Summary
				if s.Error != "" {
					sum += ": " + s.Error
				}
				rows = append(rows, []string{s.ID, state, v, sum})
			}
			st.Table(os.Stdout, []string{"INTEGRATION", "STATE", "VERSION", "SUMMARY"}, rows)
			return nil
		},
	}
	c.Flags().BoolVar(&details, "details", false, i18n.T("print every fact and the next commands"))
	return c
}
