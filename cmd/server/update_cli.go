package main

import (
	"context"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/update"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The same one-click update the console page drives, for the two cases a page cannot
// serve: the process is not running at all, and somebody is ssh'd in with a keyboard.
// Keeping it in the binary rather than only in a shell script means one implementation of
// "fetch, fast-forward, rebuild, swap" instead of two that can disagree. The update
// source is read from the same config.yaml field the page saves to, so the keyboard and
// the button can never update from different repositories.
func updateCommandIfNeeded(configPath string, check, apply, rollback bool) (bool, int) {
	return updateCommandWithOptions(configPath, check, apply, rollback, false)
}

func updateCommandWithOptions(configPath string, check, apply, rollback, allowDowngrade bool) (bool, int) {
	if !check && !apply && !rollback {
		return false, 0
	}
	if update.ContainerMode() {
		fmt.Fprintln(os.Stderr, update.ContainerModeMessage)
		return true, 1
	}
	root := filepath.Dir(configPath)
	updateCfg, err := config.LoadUpdateConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to read update source: %v\n", err)
		return true, 1
	}
	channel := updateCfg.EffectiveChannel()
	opts := update.Options{
		Root:           root,
		Repo:           updateCfg.Repo,
		Channel:        channel,
		Branch:         updateCfg.Branch,
		Proxy:          updateCfg.Proxy,
		AllowDowngrade: allowDowngrade,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()

	source := strings.TrimSpace(updateCfg.Repo)
	if source == "" {
		source = update.DefaultRepoURL + " (default official repository)"
	}
	fmt.Printf("Install directory: %s\n", root)
	fmt.Printf("Update source: %s\n", source)
	if channel == update.ChannelBeta {
		fmt.Println("Update channel: Beta (follows development commits on the branch)")
		if updateCfg.Branch != "" {
			fmt.Printf("Target branch: %s\n", updateCfg.Branch)
		}
	} else {
		fmt.Println("Update channel: Stable (follows stable vX.Y.Z tags)")
	}
	if updateCfg.Proxy != "" {
		fmt.Printf("Update proxy: %s\n", update.RedactProxyURL(updateCfg.Proxy))
	}
	switch {
	case check:
		snap, err := update.Check(ctx, opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to check for updates: %v\n", err)
			return true, 1
		}
		printSnapshot(snap)
		if !snap.Installed || snap.CheckError != "" {
			return true, 1
		}
		return true, 0
	case apply:
		res, err := update.Apply(ctx, opts, func(s update.Step) {
			fmt.Printf("[%s] %s\n", s.Phase, s.Message)
		})
		if res != nil {
			printResult(res)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Update did not complete: %v\n", err)
			return true, 1
		}
		fmt.Println("Source and binary are in place; restart the service for the new code to take effect.")
		return true, 0
	case rollback:
		res, err := update.Rollback(ctx, opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Rollback did not complete: %v\n", err)
			return true, 1
		}
		printResult(res)
		return true, 0
	}
	return true, 0
}

func printSnapshot(s *update.Snapshot) {
	if !s.Installed {
		fmt.Printf("This directory is not a git work tree (%s), so it cannot be updated automatically\n", s.Root)
		return
	}
	if s.Channel == update.ChannelStable {
		tag := s.TargetTag
		if tag == "" {
			tag = "?"
		}
		fmt.Printf("Local branch %s / commit %s (%s), latest stable tag %s\n", s.Branch, s.Commit, s.Subject, tag)
	} else {
		target := s.TargetBranch
		if target == "" {
			target = "?"
		}
		fmt.Printf("Local branch %s / commit %s (%s), update source target branch %s\n", s.Branch, s.Commit, s.Subject, target)
	}
	if s.CheckError != "" {
		fmt.Printf("Check failed: %s\n", s.CheckError)
		return
	}
	fmt.Printf("Update source latest %s (%s): %d commits behind, %d commits ahead locally\n", s.RemoteCommit, s.RemoteSubject, s.Behind, s.Ahead)
	if s.ChannelDowngrade {
		fmt.Printf("Current code is %d development commits ahead of the latest stable release %s; to confirm downgrading to stable, use -update -allow-downgrade\n", s.Ahead, s.TargetTag)
	}
	for _, c := range s.Incoming {
		fmt.Printf("  ○ %s %s\n", c.Commit, c.Subject)
	}
	if s.Behind > len(s.Incoming) {
		fmt.Printf("  … (%d total, showing %d)\n", s.Behind, len(s.Incoming))
	}
	if len(s.BlockingChanges) > 0 {
		fmt.Printf("Local modifications found in %d source file(s); the update will refuse to run:\n", len(s.BlockingChanges))
		for _, c := range s.BlockingChanges {
			fmt.Printf("  ! %s (%s)\n", c.Path, c.Status)
		}
	}
	if !s.CanBuild {
		fmt.Println("No Go toolchain found locally: the update will copy source only and will not rebuild")
	}
	if s.BuildPending {
		fmt.Println("The previous update left a build pending (source is in place, but the binary is still old): install a Go toolchain and re-run the update to finish it")
	}
	if s.HasRollback {
		fmt.Printf("Can roll back to %s\n", s.RollbackTo)
	}
}

func printResult(r *update.Result) {
	moved := r.Commits > 0 || r.ToCommit != r.FromCommit
	if !moved && !r.BinaryBuilt {
		fmt.Println("Already up to date; nothing changed")
		return
	}
	if moved {
		fmt.Printf("%s → %s (%d commits, %d files changed, took %s)\n", r.FromCommit, r.ToCommit, r.Commits, r.FilesTouched, r.Duration)
	} else {
		// commits == 0 but a binary was built: a retry that finished a build the previous
		// attempt could not. Saying "Already up to date; nothing changed" here would bury the one thing
		// that did happen.
		fmt.Printf("Source is already up to date (%s); the binary was rebuilt this time\n", r.ToCommit)
	}
	if len(r.KeptContent) > 0 {
		fmt.Printf("Kept %d local content file(s) (roles/skills/tools, etc.) that were not overwritten by upstream:\n", len(r.KeptContent))
		for _, p := range r.KeptContent {
			fmt.Printf("  = %s\n", p)
		}
	}
	if r.BinaryBuilt {
		fmt.Printf("Binary replaced: %s (previous version kept at %s for rollback)\n", r.BinaryPath, r.PrevBinary)
	}
}
