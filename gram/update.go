package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/brotherlogic/gramophile/selfupdate"
)

const updateCommandHelp = "Update gram to the latest release (usage: gram update [--force])"

var (
	newGramUpdater   = func() *selfupdate.GitHubUpdater { return selfupdate.NewGitHubUpdater("gram", "gram-cli") }
	updateTargetPath = ""
)

func GetUpdate() *CLIModule {
	return &CLIModule{
		Command:      "update",
		Help:         updateCommandHelp,
		Experimental: false,
		LocalExecute: runUpdate,
		Execute: func(ctx context.Context, args []string) error {
			return runUpdate(ctx, args, os.Stdout, os.Stderr)
		},
	}
}

func runUpdate(ctx context.Context, args []string, stdout, _ io.Writer) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	force := fs.Bool("force", false, "force update even on development builds")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(stdout, "%s\n", updateCommandHelp)
			return nil
		}
		return fmt.Errorf("invalid update arguments: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (usage: gram update [--force])", fs.Arg(0))
	}

	current := resolveVersion()
	isDev := selfupdate.IsDevVersion(current)
	if isDev && !*force {
		return fmt.Errorf("refusing to update development build (%s); run 'gram update --force' to overwrite with the latest release", current)
	}

	checkVersion := current
	if *force && isDev {
		checkVersion = ""
	}

	updater := newGramUpdater()
	release, err := updater.CheckForUpdate(ctx, checkVersion)
	if err != nil {
		return fmt.Errorf("failed to check for updates: %w", err)
	}

	if release == nil {
		_ = writeUpdateCheckCache(updateCheckCache{
			CheckedAt:     updateCheckNow().UTC(),
			LatestVersion: current,
		})
		fmt.Fprintf(stdout, "gram is already up to date (%s)\n", current)
		return nil
	}

	if err := updater.DownloadAndApply(ctx, release, updateTargetPath); err != nil {
		return fmt.Errorf("failed to apply update: %w", err)
	}

	_ = writeUpdateCheckCache(updateCheckCache{
		CheckedAt:     updateCheckNow().UTC(),
		LatestVersion: release.Version,
	})
	fmt.Fprintf(stdout, "Updated gram from %s to %s\n", current, release.Version)
	return nil
}
