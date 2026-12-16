package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
)

// configFile is the file `config set/unset/edit/init` change: the user
// file (or --config), or the project file with --project.
func (a *app) configFile(project bool) (string, error) {
	if project {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return filepath.Join(config.ProjectDir(cwd), "config.json"), nil
	}
	if a.cfgPath != "" {
		return a.cfgPath, nil
	}
	return config.UserFile(), nil
}

func completeConfigKeys(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		if args[0] == "theme.preset" && len(args) == 1 {
			return config.PresetNames(), cobra.ShellCompDirectiveNoFileComp
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return config.Keys(), cobra.ShellCompDirectiveNoFileComp
}

func (a *app) configSubs(c *cobra.Command) {
	var project, force bool
	projectFlag := func(cmd *cobra.Command) *cobra.Command {
		cmd.Flags().BoolVar(&project, "project", false, i18n.T("change .interlace/config.json in the working directory"))
		return cmd
	}
	done := func(file string) {
		fmt.Fprintln(os.Stderr, a.styles(os.Stderr).Muted.Render("# "+file))
	}
	c.AddCommand(projectFlag(&cobra.Command{
		Use:   "path",
		Short: i18n.T("Print the user config file path"),
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			f, err := a.configFile(project)
			fmt.Println(f)
			return err
		},
	}))
	c.AddCommand(&cobra.Command{
		Use:   "keys",
		Short: i18n.T("List the settable keys"),
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if a.json {
				return a.printJSON(config.Keys())
			}
			fmt.Println(strings.Join(config.Keys(), "\n"))
			return nil
		},
	})
	c.AddCommand(&cobra.Command{
		Use:               "get KEY",
		Short:             i18n.T("Print one effective value (theme.accent, keys.palette, …)"),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeConfigKeys,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := a.load()
			if err != nil {
				return err
			}
			v, err := config.Get(cfg.Redacted(), args[0])
			if err != nil {
				return err
			}
			if s, ok := v.(string); ok && !a.json {
				fmt.Println(s)
				return nil
			}
			return a.printJSON(v)
		},
	})
	c.AddCommand(projectFlag(&cobra.Command{
		Use:               "set KEY VALUE…",
		Short:             i18n.T("Set a key in the config file (lists: a,b or a JSON array)"),
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completeConfigKeys,
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := a.configFile(project)
			if err != nil {
				return err
			}
			if err := config.Set(f, args[0], strings.Join(args[1:], " "), project); err != nil {
				return err
			}
			done(f)
			return nil
		},
	}))
	c.AddCommand(projectFlag(&cobra.Command{
		Use:               "unset KEY",
		Short:             i18n.T("Remove a key from the config file (back to the default)"),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeConfigKeys,
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := a.configFile(project)
			if err != nil {
				return err
			}
			if err := config.Unset(f, args[0]); err != nil {
				return err
			}
			done(f)
			return nil
		},
	}))
	initCmd := projectFlag(&cobra.Command{
		Use:   "init",
		Short: i18n.T("Write a starting config file"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := a.configFile(project)
			if err != nil {
				return err
			}
			if err := config.Init(f, project, force); err != nil {
				return err
			}
			done(f)
			return nil
		},
	})
	initCmd.Flags().BoolVar(&force, "force", false, i18n.T("overwrite an existing file"))
	c.AddCommand(initCmd)
	c.AddCommand(projectFlag(&cobra.Command{
		Use:   "edit",
		Short: i18n.T("Open the config file in $VISUAL or $EDITOR, then check it"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := a.configFile(project)
			if err != nil {
				return err
			}
			if _, err := os.Stat(f); os.IsNotExist(err) {
				if err := config.Init(f, project, false); err != nil {
					return err
				}
			}
			if err := config.EditorCommand(f).Run(); err != nil {
				return err
			}
			if err := config.Check(f); err != nil {
				return fmt.Errorf("%w (run `interlace config edit` again)", err)
			}
			done(f)
			return nil
		},
	}))
}
