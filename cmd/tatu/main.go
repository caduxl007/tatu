// Command tatu is the CLI that exposes the library. The menu bar app
// consumes this binary via JSON.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/caduxl007/tatu/clean"
	"github.com/caduxl007/tatu/core"
	"github.com/caduxl007/tatu/purge"
	"github.com/caduxl007/tatu/scan"
	"github.com/caduxl007/tatu/status"
	"github.com/caduxl007/tatu/ui"
	"github.com/caduxl007/tatu/uninstall"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "clean":
		err = cmdClean(os.Args[2:])
	case "scan":
		err = cmdScan(os.Args[2:])
	case "status":
		err = cmdStatus(os.Args[2:])
	case "history":
		err = cmdHistory(os.Args[2:])
	case "whitelist":
		err = cmdWhitelist(os.Args[2:])
	case "uninstall":
		err = cmdUninstall(os.Args[2:])
	case "purge":
		err = cmdPurge(os.Args[2:])
	case "version":
		if ui.IsTTY(os.Stdout) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" {
			ui.Banner(os.Stdout, Version)
		} else {
			fmt.Println(Version)
		}
	case "help", "-h", "--help":
		usageTo(os.Stdout)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// Version is set at release time (ldflags -X).
var Version = "dev"

// encodeThen writes the JSON and only then reports an oplog failure.
func encodeThen(log *core.OpLog, v any) error {
	if err := json.NewEncoder(os.Stdout).Encode(v); err != nil {
		return err
	}
	return oplogErr(log)
}

// oplogErr: the operation happened but operations.log failed — report it
// as an error (non-zero exit code) instead of carrying on silently (rule 9).
func oplogErr(log *core.OpLog) error {
	if err := log.Err(); err != nil {
		return fmt.Errorf("the operation was executed, but operations.log failed (incomplete history): %w", err)
	}
	return nil
}

// noArgs refuses stray arguments. The flag package STOPS at the first
// non-flag argument: in `tatu purge --yes ~/code --dry-run` the --dry-run was
// ignored and the cleanup ran for real.
func noArgs(fs *flag.FlagSet, cmd string) error {
	if fs.NArg() == 0 {
		return nil
	}
	return fmt.Errorf("%s: unexpected argument %q — flags take no stray values (e.g. --older-than 30d), and everything after it would be ignored, including --dry-run", cmd, fs.Arg(0))
}

// confirmReal is the real-mode gate (rule 1 / ADR-003) for EVERY destructive
// command: --dry-run and --yes pass straight through; without a TTY it
// refuses; on a TTY only an exact "SIM" confirms.
//
// preview prints what will be affected IMMEDIATELY before the prompt (rule 1:
// nobody confirms blind); it returns true if a prompt was shown — the caller
// does not need to list again.
func confirmReal(cmd, prompt string, dryRun, yes bool, preview func(io.Writer)) (bool, error) {
	fi, err := os.Stdin.Stat()
	tty := err == nil && fi.Mode()&os.ModeCharDevice != 0
	return confirmGateWithPreview(os.Stdin, tty, os.Stdout, cmd, prompt, dryRun, yes, preview)
}

func confirmGateWithPreview(in io.Reader, tty bool, out io.Writer, cmd, prompt string, dryRun, yes bool, preview func(io.Writer)) (bool, error) {
	if dryRun || yes || !tty {
		return false, confirmGate(in, tty, out, cmd, prompt, dryRun, yes)
	}
	if preview != nil {
		preview(out)
		fmt.Fprintln(out)
	}
	return true, confirmGate(in, tty, out, cmd, prompt, dryRun, yes)
}

// confirmGate is confirmReal with injected input/output. It reads the whole
// LINE: fmt.Scanln read only the first word, so "SIM junk" used to confirm.
func confirmGate(in io.Reader, tty bool, out io.Writer, cmd, prompt string, dryRun, yes bool) error {
	if dryRun || yes {
		return nil
	}
	if !tty {
		return fmt.Errorf("%s: real mode requires --yes (or --dry-run for a preview). Review the preview first", cmd)
	}
	fmt.Fprintf(out, "%s\nConfirm? [type SIM] ", prompt)
	line, _ := bufio.NewReader(in).ReadString('\n')
	if strings.TrimSpace(line) != "SIM" {
		return fmt.Errorf("%s: aborted by user", cmd)
	}
	return nil
}

func usage() {
	usageTo(os.Stderr)
}

func usageTo(w io.Writer) {
	ui.Banner(w, Version)
	fmt.Fprint(w, `
Usage:
  tatu clean [--dry-run] [--yes] [--json]  Cleanup. Real mode requires --yes or confirmation; ALWAYS review --dry-run first
  tatu scan <path> [--json]                Measure a directory (30s deadline)
  tatu status [--json] [--watch [--interval 2s]]  Health snapshot; --watch = NDJSON stream
  tatu history [--json]                    Operation history
  tatu whitelist                           Show the whitelist and where to edit it
  tatu uninstall --list [--json]           List installed apps
  tatu uninstall --bundle <id> [--dry-run] [--with-data] [--yes] [--json]
                                           Uninstall (bundle goes to the Trash;
                                           personal data only with --with-data)
  tatu purge [--older-than 7d] [--dry-run] [--yes] [--json] [--roots]
                                           Remove idle project artifacts
                                           (node_modules, target, dist…)
  tatu version
`)
}

func humanSize(b int64) string {
	const kb, mb, gb = 1 << 10, 1 << 20, 1 << 30
	switch {
	case b >= gb:
		return fmt.Sprintf("%.1fGB", float64(b)/gb)
	case b >= mb:
		return fmt.Sprintf("%.1fMB", float64(b)/mb)
	case b >= kb:
		return fmt.Sprintf("%.1fKB", float64(b)/kb)
	default:
		return fmt.Sprintf("%dB", b)
	}
}

// durationFlag is a flag.Value that accepts the stdlib units (ns…h) PLUS
// "d" (days) and "w" (weeks), which time.ParseDuration does not support — the
// --older-than 30d examples could not parse any other way.
type durationFlag time.Duration

func (d *durationFlag) String() string { return time.Duration(*d).String() }

func (d *durationFlag) Set(v string) error {
	n := v
	unit := time.Second
	switch {
	case strings.HasSuffix(v, "d"):
		unit, n = 24*time.Hour, strings.TrimSuffix(v, "d")
	case strings.HasSuffix(v, "w"):
		unit, n = 7*24*time.Hour, strings.TrimSuffix(v, "w")
	default:
		parsed, err := time.ParseDuration(v)
		if err != nil || parsed < 0 {
			return fmt.Errorf("invalid duration %q (units: s, m, h, d, w — e.g. 30d)", v)
		}
		*d = durationFlag(parsed)
		return nil
	}
	// multiplying time.Duration×time.Duration is ns×ns and OVERFLOWS:
	// we parse the count as an integer and multiply just once.
	count, err := strconv.Atoi(n)
	if err != nil || count < 0 {
		return fmt.Errorf("invalid duration %q (e.g. 30d, 2w)", v)
	}
	*d = durationFlag(time.Duration(count) * unit)
	return nil
}

// printPurgeArtifacts lists artifacts per project (✓ eligible, ◎ kept and
// why) and returns the eligible total.
func printPurgeArtifacts(w io.Writer, arts []purge.Artifact) int64 {
	byProject := map[string][]purge.Artifact{}
	var order []string
	for _, a := range arts {
		if _, ok := byProject[a.Project]; !ok {
			order = append(order, a.Project)
		}
		byProject[a.Project] = append(byProject[a.Project], a)
	}
	sort.Strings(order)
	var eligibleTotal int64
	for _, proj := range order {
		ui.Section(w, proj)
		for _, a := range byProject[proj] {
			idle := ui.HumanAge(a.Idle)
			if !a.Eligible {
				ui.Item(w, "◎", ui.Yellow, a.Name, ui.HumanBytes(a.Size), fmt.Sprintf("idle %s · %s", idle, a.Reason))
				continue
			}
			eligibleTotal += a.Size
			ui.Item(w, "✓", ui.Green, a.Name, ui.HumanBytes(a.Size), fmt.Sprintf("idle %s", idle))
		}
	}
	return eligibleTotal
}

func printOrphans(w io.Writer, orphans []uninstall.Orphan, mark string) {
	for _, o := range orphans {
		fmt.Fprintf(w, "  %s %-10s %12s  %s\n", mark, o.Kind, ui.HumanBytes(o.Size), ui.Safe(ui.TrimHome(o.Path)))
	}
}

// printUninstallPlan: the bundle and, with --with-data, EACH leftover that
// goes with it (the user confirms seeing what goes, not just the app name).
func printUninstallPlan(w io.Writer, p *uninstall.Plan) {
	if p.Refusal != "" {
		fmt.Fprintf(w, "  ✗ %s — %s\n", ui.Safe(p.App.Name), ui.Safe(p.Refusal))
		return
	}
	fmt.Fprintf(w, "  → %-28s %12s  %s\n", ui.Safe(p.App.Name), ui.HumanBytes(p.BundleBytes), ui.Safe(ui.TrimHome(p.App.Path)))
	if !p.WithData {
		if len(p.Leftovers) > 0 {
			fmt.Fprintf(w, "    (%d leftovers stay — use --with-data to include them)\n", len(p.Leftovers))
		}
		return
	}
	for _, lo := range p.Leftovers {
		fmt.Fprintf(w, "    → %-10s %12s  %s\n", lo.Kind, ui.HumanBytes(lo.Size), ui.Safe(ui.TrimHome(lo.Path)))
	}
}

// printCleanPlan lists the plan by section (what goes, what stays and why).
func printCleanPlan(w io.Writer, plan []clean.PlanItem, olderThan time.Duration, mode string) {
	if ui.IsTTY(w) {
		fmt.Fprintf(w, "\033[1mClean — %s\033[0m\n", mode)
	} else {
		fmt.Fprintf(w, "Clean — %s\n", mode)
	}
	if olderThan > 0 {
		fmt.Fprintf(w, "%s(age rule: idle for more than %s)%s\n", ui.Dim, durString(olderThan), ui.Reset)
	}

	sections := []struct {
		kinds []clean.Kind
		label string
	}{
		{[]clean.Kind{clean.KindDevCache}, "Developer tools"},
		{[]clean.Kind{clean.KindBrowser}, "Browsers"},
		{[]clean.Kind{clean.KindUserCache}, "User essentials"},
		{[]clean.Kind{clean.KindLogs}, "Logs"},
	}
	shown := map[string]bool{}
	for _, sec := range sections {
		var items []clean.PlanItem
		for _, it := range plan {
			if shown[it.Target.ID] {
				continue
			}
			for _, k := range sec.kinds {
				if it.Target.Kind == k {
					items = append(items, it)
					shown[it.Target.ID] = true
				}
			}
		}
		if len(items) == 0 {
			continue
		}
		ui.Section(w, sec.label)
		for _, it := range items {
			label, path := it.Target.Label, ui.TrimHome(it.Target.Path)
			switch {
			case it.Whitelisted:
				ui.Item(w, "◎", ui.Yellow, label, "whitelisted", path)
			case it.Error != "":
				ui.Item(w, "✗", ui.Red, label, "skipped", path+" · "+it.Error)
			case it.Size == 0:
				ui.Item(w, "·", ui.Dim, label, ui.HumanBytes(0), path)
			default:
				age := ""
				if !it.ModTime.IsZero() && olderThan > 0 {
					age = fmt.Sprintf(" · idle ≤%s", ui.HumanAge(time.Since(it.ModTime)))
				}
				ui.Item(w, "✓", ui.Green, label, ui.HumanBytes(it.Size), path+age)
			}
		}
	}
}

// minPurgeAge: below this, purge would delete artifacts of projects in use.
const minPurgeAge = 24 * time.Hour

// planTotal sums the eligible bytes (not refused/whitelisted) of the plan.
func planTotal(plan []clean.PlanItem) int64 {
	var t int64
	for _, it := range plan {
		if it.Error == "" && !it.Whitelisted {
			t += it.Size
		}
	}
	return t
}

func cmdClean(args []string) error {
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	dryRun := fs.Bool("dry-run", false, "preview only, do not delete")
	yes := fs.Bool("yes", false, "confirm the real cleanup (required without --dry-run)")
	var olderThan durationFlag
	fs.Var(&olderThan, "older-than", "only clean what has been idle for more than DURATION (e.g. 30d, 2w); default = everything")
	asJSON := fs.Bool("json", false, "stable JSON output")
	fs.Parse(args)
	if err := noArgs(fs, "clean"); err != nil {
		return err
	}

	targets := clean.DefaultTargets()

	// Measurement with live feedback (TTY): spinner + running totals.
	sp := ui.NewSpinner(os.Stderr, "Loading whitelist…")
	plan, err := clean.PlanWithOpts(context.Background(), targets, clean.Options{
		OlderThan: time.Duration(olderThan),
		OnProgress: func(label string, e scan.Entry) {
			if *asJSON {
				return
			}
			sp.Update("Measuring " + label + "…")
			sp.Detail(fmt.Sprintf("%s · %s files", ui.HumanBytes(e.Size), humanCount(e.Files)))
		},
	})
	sp.Stop()
	if err != nil {
		if !*asJSON {
			sp.Fail("whitelist unreadable — cleanup aborted (fail-closed)")
		}
		return err // fail-closed: an unreadable whitelist aborts here
	}

	// Confirmation gate AFTER the plan: the user confirms seeing what will be
	// affected (and with the whitelist already validated — fail-closed first).
	previewed, err := confirmReal("clean", fmt.Sprintf("⚠  This will DELETE the items above (%s in total), bypassing the Trash.", ui.HumanBytes(planTotal(plan))), *dryRun, *yes,
		func(w io.Writer) { printCleanPlan(w, plan, time.Duration(olderThan), "WILL REMOVE") })
	if err != nil {
		return err
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}
	total, freed := clean.ExecuteWithOpts(context.Background(), plan, *dryRun, log, clean.Options{OlderThan: time.Duration(olderThan)})

	if *asJSON {
		out := struct {
			DryRun        bool             `json:"dry_run"`
			OlderThan     string           `json:"older_than,omitempty"`
			Plan          []clean.PlanItem `json:"plan"`
			TotalFreed    int64            `json:"total_freed"`
			FreedByTarget map[string]int64 `json:"freed_by_target"`
		}{*dryRun, durString(time.Duration(olderThan)), plan, total, freed}
		return encodeThen(log, out)
	}

	if !previewed {
		mode := "REMOVE"
		if *dryRun {
			mode = "PREVIEW (dry-run)"
		}
		printCleanPlan(os.Stdout, plan, time.Duration(olderThan), mode)
	}

	verb := "Freed"
	if *dryRun {
		verb = "Would free"
	}
	fmt.Printf("\n%s %s%s\n", verb, ui.HumanBytes(total), ui.Reset)
	return oplogErr(log)
}

func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "stable JSON output")
	budget := fs.Duration("budget", 30*time.Second, "total scan deadline")
	fs.Parse(args)
	if fs.NArg() < 1 {
		return fmt.Errorf("scan: provide a path")
	}
	root := fs.Arg(0)
	res := scan.Tree(context.Background(), root, *budget)

	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(res)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintf(w, "Scan %s (%s)\n\n", root, res.Status)
	for _, e := range res.Entries {
		marker := ""
		if e.IsDir {
			marker = "/"
		}
		fmt.Fprintf(w, "  %12s\t%s%s\t%d files\n", humanSize(e.Size), ui.Safe(e.Name), marker, e.Files)
	}
	fmt.Fprintf(w, "\nTotal: %s · %d files · status: %s\n", humanSize(res.TotalSize), res.TotalFiles, res.Status)
	return w.Flush()
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "stable JSON output")
	watch := fs.Bool("watch", false, "continuous NDJSON stream (for the menu bar app)")
	interval := fs.Duration("interval", 2*time.Second, "watch interval (minimum 250ms)")
	fs.Parse(args)
	if err := noArgs(fs, "status"); err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if *watch {
		// Watch is always NDJSON (one JSON line per snapshot).
		enc := json.NewEncoder(os.Stdout)
		return status.Watch(ctx, *interval, func(s *status.Snapshot) {
			enc.Encode(s) // unbuffered stdout: each line is emitted immediately
		})
	}

	s := status.Collect(ctx)

	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(s)
	}
	fmt.Printf("%s — %s\n", s.Host, s.Time.Format(time.RFC3339))
	for _, d := range s.Disks {
		fmt.Printf("  Disk %s  %.1f%% used  %s free of %s\n",
			d.MountPoint, d.UsedPct, humanSize(int64(d.FreeBytes)), humanSize(int64(d.TotalBytes)))
	}
	if s.Memory != nil {
		fmt.Printf("  Memory     %.1f%% used  %s of %s\n",
			s.Memory.UsedPercent, humanSize(int64(s.Memory.UsedBytes)), humanSize(int64(s.Memory.TotalBytes)))
	}
	for _, e := range s.CollectErrs {
		fmt.Fprintf(os.Stderr, "  warn: %s\n", ui.Safe(fmt.Sprint(e)))
	}
	return nil
}

func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	list := fs.Bool("list", false, "list installed apps")
	bundle := fs.String("bundle", "", "bundle ID of the app to uninstall")
	withData := fs.Bool("with-data", false, "also remove personal data (prefs, Application Support)")
	leftovers := fs.Bool("leftovers", false, "clean leftovers of ALREADY uninstalled apps (orphans)")
	dryRun := fs.Bool("dry-run", false, "preview only")
	yes := fs.Bool("yes", false, "confirm real execution")
	asJSON := fs.Bool("json", false, "stable JSON output")
	fs.Parse(args)
	if err := noArgs(fs, "uninstall"); err != nil {
		return err
	}

	if *leftovers {
		return runOrphans(*dryRun, *yes, *asJSON)
	}

	if *list {
		apps := uninstall.ListApps()
		if *asJSON {
			return json.NewEncoder(os.Stdout).Encode(apps)
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "Installed apps:")
		for _, a := range apps {
			state := ""
			if a.Running {
				state = " (running)"
			}
			fmt.Fprintf(w, "  %-40s %12s\t%s%s\n", ui.Safe(a.BundleID), humanSize(a.Size), ui.Safe(a.Name), state)
		}
		return w.Flush()
	}

	if *bundle == "" {
		return runInteractiveUninstall(*withData, *dryRun, *yes, *asJSON)
	}
	return runSingleUninstall(*bundle, *withData, *dryRun, *yes, *asJSON)
}

// runInteractiveUninstall is the picker flow: select apps → review →
// confirm → execute as a batch. Requires a TTY (Select refuses a pipe).
func runInteractiveUninstall(withData, dryRun, yes, asJSON bool) error {
	apps := uninstall.ListApps()
	if len(apps) == 0 {
		fmt.Println("No apps found in the roots:", strings.Join(uninstall.AppsRoots, ", "))
		return nil
	}
	items := make([]ui.SelectItem, len(apps))
	for i, a := range apps {
		hint := ""
		if a.Running {
			hint = "running — quit it first"
		}
		items[i] = ui.SelectItem{
			Label:    a.Name,
			Right:    ui.HumanBytes(a.Size),
			Detail:   a.BundleID,
			Disabled: a.Running,
			Hint:     hint,
		}
	}
	res, err := ui.Select(os.Stdout, "Uninstall — select apps", items)
	if err != nil {
		return err
	}
	if res.Aborted || len(res.Selected) == 0 {
		fmt.Println("Nothing selected.")
		return nil
	}
	var ids []string
	for _, i := range res.Selected {
		ids = append(ids, apps[i].BundleID)
	}
	// reuse the picker listing: no second scan between enter and confirmation
	pm := uninstall.PlanMultiOfApps(apps, ids, withData)
	return runBatch(pm, dryRun, yes, asJSON)
}

// runBatch reviews and executes a multi-app plan.
func runBatch(pm *uninstall.PlanMulti, dryRun, yes, asJSON bool) error {
	var names []string
	for _, p := range pm.Plans {
		names = append(names, p.App.Name)
	}
	if _, err := confirmReal("uninstall", fmt.Sprintf("⚠  Uninstall %d app(s): %s — bundles and selected data go to the Trash.", len(names), ui.Safe(strings.Join(names, ", "))), dryRun, yes,
		func(w io.Writer) {
			for _, p := range pm.Plans {
				printUninstallPlan(w, p)
			}
		}); err != nil {
		return err
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}
	var total int64
	type result struct {
		App   string `json:"app"`
		Freed int64  `json:"freed"`
		Note  string `json:"note,omitempty"`
	}
	var results []result
	for _, p := range pm.Plans {
		n, execErr := uninstall.Execute(p, dryRun, log)
		note := ""
		if execErr != nil {
			note = execErr.Error()
		} else if pm.SharedData[p.App.BundleID] {
			note = "personal data kept: another copy of the app is still installed"
		}
		total += n
		results = append(results, result{p.App.Name, n, note})
	}

	if asJSON {
		return encodeThen(log, struct {
			Plans   []uninstall.Plan `json:"plans"`
			DryRun  bool             `json:"dry_run"`
			Freed   int64            `json:"freed"`
			Results interface{}      `json:"results"`
		}{nilIfEmptyPlans(pm.Plans), dryRun, total, results})
	}
	mode := "PREVIEW (dry-run)"
	if !dryRun {
		mode = "EXECUTED"
	}
	fmt.Printf("\033[1mUninstall — %s\033[0m\n", mode)
	for _, r := range results {
		line := fmt.Sprintf("  %-36s %12s", r.App, ui.HumanBytes(r.Freed))
		if r.Note != "" {
			line += "  " + ui.Dim + r.Note + ui.Reset
		}
		fmt.Println(line)
	}
	verb := "Freed"
	if dryRun {
		verb = "Would free"
	}
	fmt.Printf("\n%s %s\n", verb, ui.HumanBytes(total))
	return oplogErr(log)
}

func nilIfEmptyPlans(plans []*uninstall.Plan) []uninstall.Plan {
	out := make([]uninstall.Plan, 0, len(plans))
	for _, p := range plans {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// runOrphans detects and cleans leftovers of already uninstalled apps.
func runOrphans(dryRun, yes, asJSON bool) error {
	sp := ui.NewSpinner(os.Stderr, "Looking for orphaned leftovers…")
	orphans := uninstall.FindOrphans()
	if !asJSON {
		if len(orphans) == 0 {
			sp.Success("no orphaned leftovers found")
			return nil
		}
		sp.Success(fmt.Sprintf("%d orphaned leftovers", len(orphans)))
	} else {
		sp.Stop()
	}

	previewed, err := confirmReal("uninstall --leftovers", fmt.Sprintf("⚠  Move the %d leftovers above to the Trash?", len(orphans)), dryRun, yes,
		func(w io.Writer) { printOrphans(w, orphans, "→") })
	if err != nil {
		return err
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}
	total, errs := uninstall.ExecuteOrphans(orphans, dryRun, log)
	if asJSON {
		return encodeThen(log, struct {
			DryRun  bool               `json:"dry_run"`
			Orphans []uninstall.Orphan `json:"orphans"`
			Freed   int64              `json:"freed"`
			Errors  []string           `json:"errors,omitempty"`
		}{dryRun, orphans, total, errStrings(errs)})
	}
	if !previewed {
		printOrphans(os.Stdout, orphans, "✓")
	}
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "  ✗ %s\n", ui.Safe(fmt.Sprint(e)))
	}
	verb := "Freed"
	if dryRun {
		verb = "Would free"
	}
	fmt.Printf("\n%s %s\n", verb, ui.HumanBytes(total))
	return oplogErr(log)
}

func errStrings(errs []error) []string {
	var out []string
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

func runSingleUninstall(bundle string, withData, dryRun, yes, asJSON bool) error {
	plan, err := uninstall.PlanUninstall(bundle, withData)
	if err != nil {
		return err
	}
	if _, err := confirmReal("uninstall", fmt.Sprintf("⚠  Uninstall %s (%s) — goes to the Trash.", ui.Safe(plan.App.Name), ui.Safe(plan.App.BundleID)), dryRun, yes,
		func(w io.Writer) { printUninstallPlan(w, plan) }); err != nil {
		return err
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}
	total, err := uninstall.Execute(plan, dryRun, log)

	if asJSON {
		out := struct {
			Plan   *uninstall.Plan `json:"plan"`
			DryRun bool            `json:"dry_run"`
			Freed  int64           `json:"freed"`
			Error  string          `json:"error,omitempty"`
		}{plan, dryRun, total, errToMsg(err)}
		return encodeThen(log, out)
	}
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	mode := "PREVIEW (dry-run)"
	if !dryRun {
		mode = "EXECUTED"
	}
	fmt.Fprintf(w, "Uninstall %s — %s\n\n", ui.Safe(plan.App.Name), mode)
	fmt.Fprintf(w, "  Bundle → Trash                %12s\t%s\n", humanSize(plan.BundleBytes), ui.Safe(plan.App.Path))
	for _, lo := range plan.Leftovers {
		action := "kept (use --with-data)"
		if withData {
			action = "removed → Trash"
		}
		fmt.Fprintf(w, "  %-28s %12s\t%s [%s]\n", string(lo.Kind), humanSize(lo.Size), ui.Safe(lo.Path), action)
	}
	fmt.Fprintf(w, "\n%s: %s\n", map[bool]string{true: "Would free", false: "Freed"}[dryRun], humanSize(total))
	if err := w.Flush(); err != nil {
		return err
	}
	return oplogErr(log)
}

func errToMsg(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func durString(d time.Duration) string {
	if d == 0 {
		return ""
	}
	day := 24 * time.Hour
	switch {
	case d%(7*day) == 0:
		return fmt.Sprintf("%dw", int(d/(7*day)))
	case d%day == 0:
		return fmt.Sprintf("%dd", int(d/day))
	default:
		return d.String()
	}
}

func humanCount(n int64) string {
	switch {
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func cmdPurge(args []string) error {
	fs := flag.NewFlagSet("purge", flag.ExitOnError)
	dryRun := fs.Bool("dry-run", false, "preview only, do not delete")
	yes := fs.Bool("yes", false, "confirm real execution")
	var olderThan durationFlag = durationFlag(7 * 24 * time.Hour)
	fs.Var(&olderThan, "older-than", "only purge what has been idle for more than DURATION (default 7d; accepts 30d, 2w)")
	asJSON := fs.Bool("json", false, "stable JSON output")
	roots := fs.Bool("roots", false, "show the scanned roots and how to configure them")
	fs.Parse(args)
	if err := noArgs(fs, "purge"); err != nil {
		return err
	}
	// age is the protection for ACTIVE projects: purge deletes permanently
	if time.Duration(olderThan) < minPurgeAge {
		return fmt.Errorf("purge: --older-than below the minimum of %s (%s would disable the protection of projects in use)", durString(minPurgeAge), durString(time.Duration(olderThan)))
	}

	if *roots {
		rs, err := purge.Roots()
		if err != nil {
			return err
		}
		fmt.Printf("Purge roots: %s\n", purge.ConfigPath())
		for _, r := range rs {
			fmt.Printf("  %s\n", r)
		}
		fmt.Println("\nWhen present and readable, the file replaces the default roots (one path per line, # for comments).")
		return nil
	}

	sp := ui.NewSpinner(os.Stderr, "Discovering artifacts…")
	arts, err := purge.Discover(context.Background(), time.Duration(olderThan), func(root string, found int) {
		if *asJSON {
			return
		}
		sp.Update("Scanning " + ui.TrimHome(root))
		sp.Detail(fmt.Sprintf("%d artifacts", found))
	})
	sp.Stop()
	if err != nil {
		if !*asJSON {
			switch {
			case errors.Is(err, purge.ErrUnsafeRoot):
				sp.Fail("unsafe purge root — purge aborted (fail-closed); see `tatu purge --roots`")
			case errors.Is(err, purge.ErrRootsUnreadable):
				sp.Fail("roots unreadable — purge aborted (fail-closed)")
			default:
				sp.Fail("purge aborted")
			}
		}
		return err
	}

	var eligibleBytes int64
	for _, a := range arts {
		if a.Eligible {
			eligibleBytes += a.Size
		}
	}
	previewed, err := confirmReal("purge", fmt.Sprintf("⚠  This will PERMANENTLY DELETE the ✓ artifacts above (%s, idle > %s).", ui.HumanBytes(eligibleBytes), durString(time.Duration(olderThan))), *dryRun, *yes,
		func(w io.Writer) { printPurgeArtifacts(w, arts) })
	if err != nil {
		return err
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}

	if *asJSON {
		var total int64
		for _, a := range arts {
			if a.Eligible {
				total += a.Size
			}
		}
		if !*dryRun {
			total = purge.Execute(arts, time.Duration(olderThan), log)
		}
		out := struct {
			DryRun    bool             `json:"dry_run"`
			OlderThan string           `json:"older_than"`
			Artifacts []purge.Artifact `json:"artifacts"`
			Total     int64            `json:"total"`
		}{*dryRun, durString(time.Duration(olderThan)), arts, total}
		return encodeThen(log, out)
	}

	mode := "PREVIEW (dry-run)"
	if !*dryRun {
		mode = "EXECUTED"
	}
	fmt.Printf("\033[1mPurge — %s\033[0m %s(idle > %s)%s\n", mode, ui.Dim, durString(time.Duration(olderThan)), ui.Reset)
	if len(arts) == 0 {
		fmt.Printf("  · no artifacts found in the configured roots\n")
		return nil
	}

	var eligibleTotal int64
	if previewed {
		eligibleTotal = eligibleBytes
	} else {
		eligibleTotal = printPurgeArtifacts(os.Stdout, arts)
	}

	if !*dryRun {
		eligibleTotal = purge.Execute(arts, time.Duration(olderThan), log)
	}
	verb := "Freed"
	if *dryRun {
		verb = "Would free"
	}
	fmt.Printf("\n%s %s%s\n", verb, ui.HumanBytes(eligibleTotal), ui.Reset)
	return oplogErr(log)
}

func cmdWhitelist(args []string) error {
	if len(args) > 0 { // display only; editing is done in the file (we don't pretend "add" works)
		return fmt.Errorf("whitelist: unexpected argument %q — edit %s (one path per line)", args[0], clean.WhitelistPath())
	}
	wl, err := clean.LoadWhitelist()
	if err != nil {
		return err
	}
	fmt.Printf("Whitelist: %s\n", clean.WhitelistPath())
	if len(wl.Entries) == 0 {
		fmt.Println("  (empty — no protected paths beyond the built-in rules)")
		fmt.Println("\nTo protect a path, create the file with one path per line:")
		fmt.Printf("  mkdir -p ~/.config/tatu && echo '~/Library/Caches/KeepMe' > %s\n", clean.WhitelistPath())
		return nil
	}
	for _, e := range wl.Entries {
		fmt.Printf("  %s\n", ui.Safe(e))
	}
	fmt.Println("\nTargets that conflict with these entries are kept (never cleaned).")
	return nil
}

func cmdHistory(args []string) error {
	fs := flag.NewFlagSet("history", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "stable JSON output")
	fs.Parse(args)
	if err := noArgs(fs, "history"); err != nil {
		return err
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}
	recs, err := log.Read()
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(recs)
	}
	if len(recs) == 0 {
		fmt.Println("No operations recorded yet.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	for _, r := range recs {
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\n",
			r.Time.Format("2006-01-02 15:04:05"), r.Mode, r.Action, humanSize(r.Bytes), ui.Safe(r.Path))
	}
	return w.Flush()
}
