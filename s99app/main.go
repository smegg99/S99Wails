// s99app/main.go

// s99app builds, packages, checks and releases a Wails app from the app.cue in its repository.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"github.com/smegg99/s99term"
	"github.com/spf13/cobra"

	"github.com/smegg99/s99wails/v2/internal/cli"
	"github.com/smegg99/s99wails/v2/internal/cli/catalog"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a := cli.New(os.Stderr, os.Stdout, os.Environ())
	code := a.Run(ctx, newRoot(a), os.Args[1:])
	stop()
	os.Exit(code)
}

// tool is what every command shares.
type tool struct {
	*cli.App
	config string
}

func newRoot(a *cli.App) *cobra.Command {
	t := &tool{App: a}
	cmd := &cobra.Command{Use: "s99app", Args: a.NoArgs}
	cmd.PersistentFlags().StringVar(&t.config, "config", "app.cue", "")
	// Cobra's own completion and help commands are in English only; --help covers both.
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.SetHelpCommand(&cobra.Command{Hidden: true})
	cmd.AddCommand(
		newVersionCmd(t), newGeneratedCmd(t), newNodeCmd(t),
		newPackageCmd(t), newInstallCmd(t), newNoticesCmd(t), newReleaseNotesCmd(t), newReleaseCmd(t), newFilesCmd(t),
		newInstallTestCmd(t), newUICheckCmd(t),
	)
	a.Describe(func(l *i18n.Localizer) {
		cmd.Short, cmd.Long = catalog.S99appShort(l), catalog.S99appLong(l)
		cmd.PersistentFlags().Lookup("config").Usage = catalog.S99appFlagConfig(l)
	})
	return a.Root(cmd)
}

// ok reports finished work.
func (t *tool) ok(text string, fields ...s99term.Field) {
	t.Console().Line(s99term.StatusOK, text, fields...)
}

func newVersionCmd(t *tool) *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:  "version [NEW]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if check && len(args) > 0 {
				return cli.Usage(errors.New(catalog.S99appErrCheckTakesNoVersion(t.Say())))
			}
			app, err := loadApp(t.config)
			if err != nil {
				return err
			}
			switch {
			case check:
				err = app.checkStamp()
			case len(args) > 0:
				if err = app.setVersion(args[0]); err == nil {
					err = app.stampVersion()
				}
			default:
				err = app.stampVersion()
			}
			if err != nil {
				return err
			}
			t.ok(catalog.S99appVersionCurrent(t.Say()), s99term.F("version", app.version), s99term.F("file", app.Version))
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "")
	t.Describe(func(l *i18n.Localizer) {
		cmd.Short = catalog.S99appVersionShort(l)
		cmd.Flags().Lookup("check").Usage = catalog.S99appVersionFlagCheck(l)
	})
	return cmd
}

func newGeneratedCmd(t *tool) *cobra.Command {
	cmd := &cobra.Command{
		Use:  "generated",
		Args: t.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			app, err := loadApp(t.config)
			if err != nil {
				return err
			}
			if err := errors.Join(app.checkStamp(), app.checkGenerated(cmd.Context())); err != nil {
				return err
			}
			t.ok(catalog.S99appGeneratedCurrent(t.Say()))
			return nil
		},
	}
	t.Describe(func(l *i18n.Localizer) { cmd.Short = catalog.S99appGeneratedShort(l) })
	return cmd
}

func newNodeCmd(t *tool) *cobra.Command {
	cmd := &cobra.Command{
		Use:  "node COMMAND [ARGUMENTS]",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := loadApp(t.config)
			if err != nil {
				return err
			}
			run, err := app.nodeCommand(cmd.Context(), args)
			if err != nil {
				return err
			}
			return run.Run()
		},
	}
	// Everything after the command's name is the command's own.
	cmd.Flags().SetInterspersed(false)
	t.Describe(func(l *i18n.Localizer) { cmd.Short = catalog.S99appNodeShort(l) })
	return cmd
}

func newPackageCmd(t *tool) *cobra.Command {
	cmd := &cobra.Command{
		Use:  "package",
		Args: t.NoArgs,
		RunE: t.runScript("scripts/package.sh", func(app *app) []string {
			return []string{filepath.Join("bin", app.Name), "dist"}
		}),
	}
	t.Describe(func(l *i18n.Localizer) { cmd.Short = catalog.S99appPackageShort(l) })
	return cmd
}

func newInstallCmd(t *tool) *cobra.Command {
	cmd := &cobra.Command{Use: "install", Args: t.NoArgs, RunE: t.runScript("scripts/install.sh", nil)}
	t.Describe(func(l *i18n.Localizer) { cmd.Short = catalog.S99appInstallShort(l) })
	return cmd
}

func newReleaseNotesCmd(t *tool) *cobra.Command {
	cmd := &cobra.Command{
		Use:  "release-notes",
		Args: t.NoArgs,
		RunE: t.runScript("scripts/release_check.py", func(app *app) []string {
			return []string{"notes", "CHANGELOG.md", app.version}
		}),
	}
	t.Describe(func(l *i18n.Localizer) { cmd.Short = catalog.S99appReleaseNotesShort(l) })
	return cmd
}

func newNoticesCmd(t *tool) *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:  "notices",
		Args: t.NoArgs,
		RunE: t.runScript("scripts/notices.py", func(*app) []string {
			if check {
				return []string{"--check"}
			}
			return nil
		}),
	}
	cmd.Flags().BoolVar(&check, "check", false, "")
	t.Describe(func(l *i18n.Localizer) {
		cmd.Short = catalog.S99appNoticesShort(l)
		cmd.Flags().Lookup("check").Usage = catalog.S99appNoticesFlagCheck(l)
	})
	return cmd
}

func newReleaseCmd(t *tool) *cobra.Command {
	var rehearsal bool
	targets := []string{"linux/amd64", "linux/arm64", "windows/amd64"}
	cmd := &cobra.Command{
		Use:       "release [TARGET...]",
		Args:      cobra.OnlyValidArgs,
		ValidArgs: targets,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				targets = args
			}
			return t.runScript("scripts/release.sh", func(*app) []string {
				if rehearsal {
					return append([]string{"--rehearsal"}, targets...)
				}
				return targets
			})(cmd, nil)
		},
	}
	cmd.Flags().BoolVar(&rehearsal, "rehearsal", false, "")
	t.Describe(func(l *i18n.Localizer) {
		cmd.Short, cmd.Long = catalog.S99appReleaseShort(l), catalog.S99appReleaseLong(l)
		cmd.Flags().Lookup("rehearsal").Usage = catalog.S99appReleaseFlagRehearsal(l)
	})
	return cmd
}

func newFilesCmd(t *tool) *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:  "files",
		Args: t.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			app, err := loadApp(t.config)
			if err != nil {
				return err
			}
			dir, err := filepath.Abs(out)
			if err != nil {
				return err
			}
			if err := app.writeFiles(dir); err != nil {
				return err
			}
			t.ok(catalog.S99appFilesWritten(t.Say()), s99term.F("out", out))
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "")
	_ = cmd.MarkFlagRequired("out")
	t.Describe(func(l *i18n.Localizer) {
		cmd.Short = catalog.S99appFilesShort(l)
		cmd.Flags().Lookup("out").Usage = catalog.S99appFilesFlagOut(l)
	})
	return cmd
}

// The two test commands hand their arguments to scripts that read them on their own, so --help is the script's.
func newInstallTestCmd(t *tool) *cobra.Command {
	cmd := &cobra.Command{Use: "install-test [ARGUMENTS]", DisableFlagParsing: true}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return t.runScript("install/run.py", func(*app) []string { return args })(cmd, args)
	}
	t.Describe(func(l *i18n.Localizer) { cmd.Short = catalog.S99appInstallTestShort(l) })
	return cmd
}

func newUICheckCmd(t *tool) *cobra.Command {
	cmd := &cobra.Command{Use: "ui-check [ARGUMENTS]", DisableFlagParsing: true}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return t.runScript("ui/ui-check.sh", func(*app) []string { return args })(cmd, args)
	}
	t.Describe(func(l *i18n.Localizer) { cmd.Short = catalog.S99appUiCheckShort(l) })
	return cmd
}

// runScript is a command that runs an embedded script in the app's root with the arguments args returns.
func (t *tool) runScript(script string, args func(*app) []string) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		app, err := loadApp(t.config)
		if err != nil {
			return err
		}
		argv := []string{script}
		if args != nil {
			argv = append(argv, args(app)...)
		}
		return app.script(cmd.Context(), argv...)
	}
}
