// Command tatu é o CLI que expõe a lib. O app de menu bar
// consome este binário via JSON.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/cadu/tatu/internal/clean"
	"github.com/cadu/tatu/internal/core"
	"github.com/cadu/tatu/internal/purge"
	"github.com/cadu/tatu/internal/scan"
	"github.com/cadu/tatu/internal/status"
	"github.com/cadu/tatu/internal/ui"
	"github.com/cadu/tatu/internal/uninstall"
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
		fmt.Println(Version)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// Version é atualizado no release (ldflags -X).
var Version = "dev"

func usage() {
	fmt.Fprint(os.Stderr, `tatu — limpeza segura para macOS

Usage:
  tatu clean [--dry-run] [--yes] [--json]  Limpeza. Real exige --yes ou confirmação; SEMPRE revise o --dry-run antes
  tatu scan <path> [--json]                Mede um diretório (deadline 30s)
  tatu status [--json] [--watch [--interval 2s]]  Snapshot de saúde; --watch = stream NDJSON
  tatu history [--json]                    Histórico de operações
  tatu whitelist                           Mostra a whitelist e onde editá-la
  tatu uninstall --list [--json]           Lista apps instalados
  tatu uninstall --bundle <id> [--dry-run] [--with-data] [--yes] [--json]
                                           Desinstala (bundle para a Lixeira;
                                           dados pessoais só com --with-data)
  tatu purge [--older-than 7d] [--dry-run] [--yes] [--json] [--roots]
                                           Remove artifacts de projeto idle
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

func cmdClean(args []string) error {
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	dryRun := fs.Bool("dry-run", false, "apenas prevê, não deleta")
	yes := fs.Bool("yes", false, "confirma a limpeza real (obrigatória sem --dry-run)")
	olderThan := fs.Duration("older-than", 0, "só limpa o que está idle há mais de DURAÇÃO (ex.: 30d); default = tudo")
	asJSON := fs.Bool("json", false, "saída JSON estável")
	fs.Parse(args)

	// Portão de confirmação: limpeza real só roda com --yes (não-interativo,
	// ex.: app) ou confirmação digitada em TTY. Regra: credencial
	// cacheada/sessão anterior não é consentimento renovado.
	if !*dryRun && !*yes {
		fi, err := os.Stdin.Stat()
		isTTY := err == nil && fi.Mode()&os.ModeCharDevice != 0
		if !isTTY {
			return fmt.Errorf("clean: modo real exige --yes (ou --dry-run para preview). Nunca rode limpeza real sem revisar o preview antes")
		}
		fmt.Print("⚠  Isso vai DELETAR os itens listados. Revise `tatu clean --dry-run` antes.\nConfirmar? [digite SIM] ")
		var answer string
		fmt.Scanln(&answer)
		if answer != "SIM" {
			return fmt.Errorf("clean: abortado pelo usuário")
		}
	}

	targets := clean.DefaultTargets()

	// Medição com feedback ao vivo (TTY): spinner + running totals.
	sp := ui.NewSpinner(os.Stderr, "Carregando whitelist…")
	plan, err := clean.PlanWithOpts(targets, clean.Options{
		OlderThan: *olderThan,
		OnProgress: func(label string, e scan.Entry) {
			if *asJSON {
				return
			}
			sp.Update("Medindo " + label + "…")
			sp.Detail(fmt.Sprintf("%s · %s files", ui.HumanBytes(e.Size), humanCount(e.Files)))
		},
	})
	sp.Stop()
	if err != nil {
		if !*asJSON {
			sp.Fail("whitelist ilegível — limpeza abortada (fail-closed)")
		}
		return err // fail-closed: whitelist ilegível aborta aqui
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}
	total, freed := clean.ExecuteWithOpts(plan, *dryRun, log, clean.Options{OlderThan: *olderThan})

	if *asJSON {
		out := struct {
			DryRun        bool             `json:"dry_run"`
			OlderThan     string           `json:"older_than,omitempty"`
			Plan          []clean.PlanItem `json:"plan"`
			TotalFreed    int64            `json:"total_freed"`
			FreedByTarget map[string]int64 `json:"freed_by_target"`
		}{*dryRun, durString(*olderThan), plan, total, freed}
		return json.NewEncoder(os.Stdout).Encode(out)
	}

	mode := "REMOVE"
	if *dryRun {
		mode = "PREVIEW (dry-run)"
	}
	fmt.Printf("\033[1mClean — %s\033[0m\n", mode)
	if *olderThan > 0 {
		fmt.Printf("%s(regra de idade: idle há mais de %s)%s\n", ui.Dim, durString(*olderThan), ui.Reset)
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
		ui.Section(os.Stdout, sec.label)
		for _, it := range items {
			label, path := it.Target.Label, ui.TrimHome(it.Target.Path)
			switch {
			case it.Whitelisted:
				ui.Item(os.Stdout, "◎", ui.Yellow, label, "whitelisted", path)
			case it.Error != "":
				ui.Item(os.Stdout, "✗", ui.Red, label, "skipped", path+" · "+it.Error)
			case it.Size == 0:
				ui.Item(os.Stdout, "·", ui.Dim, label, ui.HumanBytes(0), path)
			default:
				age := ""
				if !it.ModTime.IsZero() && *olderThan > 0 {
					age = fmt.Sprintf(" · idle ≤%s", ui.HumanAge(time.Since(it.ModTime)))
				}
				ui.Item(os.Stdout, "✓", ui.Green, label, ui.HumanBytes(it.Size), path+age)
			}
		}
	}

	verb := "Freed"
	if *dryRun {
		verb = "Would free"
	}
	fmt.Printf("\n%s %s%s\n", verb, ui.HumanBytes(total), ui.Reset)
	return nil
}

func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "saída JSON estável")
	budget := fs.Duration("budget", 30*time.Second, "deadline total do scan")
	fs.Parse(args)
	if fs.NArg() < 1 {
		return fmt.Errorf("scan: informe um caminho")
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
		fmt.Fprintf(w, "  %12s\t%s%s\t%d files\n", humanSize(e.Size), e.Name, marker, e.Files)
	}
	fmt.Fprintf(w, "\nTotal: %s · %d files · status: %s\n", humanSize(res.TotalSize), res.TotalFiles, res.Status)
	return w.Flush()
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "saída JSON estável")
	watch := fs.Bool("watch", false, "stream NDJSON contínuo (para o app de menu bar)")
	interval := fs.Duration("interval", 2*time.Second, "intervalo do watch (mínimo 250ms)")
	fs.Parse(args)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if *watch {
		// Watch é sempre NDJSON (uma linha JSON por snapshot).
		enc := json.NewEncoder(os.Stdout)
		return status.Watch(ctx, *interval, func(s *status.Snapshot) {
			enc.Encode(s) // stdout sem buffer: cada linha sai imediatamente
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
		fmt.Fprintf(os.Stderr, "  warn: %s\n", e)
	}
	return nil
}

func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	list := fs.Bool("list", false, "lista apps instalados")
	bundle := fs.String("bundle", "", "bundle ID do app a desinstalar")
	withData := fs.Bool("with-data", false, "remove também dados pessoais (prefs, Application Support)")
	dryRun := fs.Bool("dry-run", false, "apenas prevê")
	yes := fs.Bool("yes", false, "confirma execução real")
	asJSON := fs.Bool("json", false, "saída JSON estável")
	fs.Parse(args)

	if *list || *bundle == "" {
		apps := uninstall.ListApps()
		if *asJSON {
			return json.NewEncoder(os.Stdout).Encode(apps)
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "Apps instalados:")
		for _, a := range apps {
			state := ""
			if a.Running {
				state = " (running)"
			}
			fmt.Fprintf(w, "  %-40s %12s\t%s%s\n", a.BundleID, humanSize(a.Size), a.Name, state)
		}
		return w.Flush()
	}

	plan, err := uninstall.PlanUninstall(*bundle, *withData)
	if err != nil {
		return err
	}

	if !*dryRun && !*yes {
		fi, statErr := os.Stdin.Stat()
		isTTY := statErr == nil && fi.Mode()&os.ModeCharDevice != 0
		if !isTTY {
			return fmt.Errorf("uninstall: modo real exige --yes (ou --dry-run para preview)")
		}
		fmt.Printf("⚠  Desinstalar %s (%s) — vai para a Lixeira.\nConfirmar? [digite SIM] ", plan.App.Name, plan.App.BundleID)
		var answer string
		fmt.Scanln(&answer)
		if answer != "SIM" {
			return fmt.Errorf("uninstall: abortado pelo usuário")
		}
	}

	log, err := core.NewOpLog()
	if err != nil {
		return err
	}
	total, err := uninstall.Execute(plan, *dryRun, log)

	if *asJSON {
		out := struct {
			Plan   *uninstall.Plan `json:"plan"`
			DryRun bool            `json:"dry_run"`
			Freed  int64           `json:"freed"`
			Error  string          `json:"error,omitempty"`
		}{plan, *dryRun, total, errToMsg(err)}
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	mode := "PREVIEW (dry-run)"
	if !*dryRun {
		mode = "EXECUTADO"
	}
	fmt.Fprintf(w, "Uninstall %s — %s\n\n", plan.App.Name, mode)
	fmt.Fprintf(w, "  Bundle → Lixeira              %12s\t%s\n", humanSize(plan.BundleBytes), plan.App.Path)
	for _, lo := range plan.Leftovers {
		action := "mantido (use --with-data)"
		if *withData {
			action = "removido → Lixeira"
		}
		fmt.Fprintf(w, "  %-28s %12s\t%s [%s]\n", string(lo.Kind), humanSize(lo.Size), lo.Path, action)
	}
	fmt.Fprintf(w, "\n%s: %s\n", map[bool]string{true: "Would free", false: "Freed"}[*dryRun], humanSize(total))
	return w.Flush()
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
	return ui.HumanAge(d)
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
	dryRun := fs.Bool("dry-run", false, "apenas prevê, não deleta")
	yes := fs.Bool("yes", false, "confirma execução real")
	olderThan := fs.Duration("older-than", 7*24*time.Hour, "só purge o que está idle há mais de DURAÇÃO (default 7d)")
	asJSON := fs.Bool("json", false, "saída JSON estável")
	roots := fs.Bool("roots", false, "mostra as raízes escaneadas e como configurar")
	fs.Parse(args)

	if *roots {
		rs, err := purge.Roots()
		if err != nil {
			return err
		}
		fmt.Printf("Purge roots: %s\n", purge.ConfigPath())
		for _, r := range rs {
			fmt.Printf("  %s\n", r)
		}
		fmt.Println("\nPresente e legível, o arquivo substitui as raízes default (um caminho por linha, # comentário).")
		return nil
	}

	sp := ui.NewSpinner(os.Stderr, "Descobrindo artifacts…")
	arts, err := purge.Discover(*olderThan, func(root string, found int) {
		if *asJSON {
			return
		}
		sp.Update("Escaneando " + ui.TrimHome(root))
		sp.Detail(fmt.Sprintf("%d artifacts", found))
	})
	sp.Stop()
	if err != nil {
		if !*asJSON {
			sp.Fail("roots ilegíveis — purge abortado (fail-closed)")
		}
		return err
	}

	if !*dryRun && !*yes {
		fi, statErr := os.Stdin.Stat()
		isTTY := statErr == nil && fi.Mode()&os.ModeCharDevice != 0
		if !isTTY {
			return fmt.Errorf("purge: modo real exige --yes (ou --dry-run para preview)")
		}
		fmt.Printf("⚠  Isso vai DELETAR PERMANENTEMENTE os artifacts elegíveis (idle > %s).\nRevise `tatu purge --dry-run` antes.\nConfirmar? [digite SIM] ", durString(*olderThan))
		var answer string
		fmt.Scanln(&answer)
		if answer != "SIM" {
			return fmt.Errorf("purge: abortado pelo usuário")
		}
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
		var runErr error
		if !*dryRun {
			total = purge.Execute(arts, *olderThan, log)
		}
		out := struct {
			DryRun    string           `json:"dry_run"`
			OlderThan string           `json:"older_than"`
			Artifacts []purge.Artifact `json:"artifacts"`
			Total     int64            `json:"total"`
			Error     string           `json:"error,omitempty"`
		}{fmt.Sprintf("%t", *dryRun), durString(*olderThan), arts, total, errToMsg(runErr)}
		return json.NewEncoder(os.Stdout).Encode(out)
	}

	mode := "PREVIEW (dry-run)"
	if !*dryRun {
		mode = "EXECUTADO"
	}
	fmt.Printf("\033[1mPurge — %s\033[0m %s(idle > %s)%s\n", mode, ui.Dim, durString(*olderThan), ui.Reset)
	if len(arts) == 0 {
		fmt.Printf("  · nenhum artifact encontrado nas raízes configuradas\n")
		return nil
	}

	// Agrupa por projeto.
	byProject := map[string][]purge.Artifact{}
	var order []string
	for _, a := range arts {
		if _, ok := byProject[a.Project]; !ok {
			order = append(order, a.Project)
		}
		byProject[a.Project] = append(byProject[a.Project], a)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })

	var eligibleTotal int64
	for _, proj := range order {
		ui.Section(os.Stdout, proj)
		for _, a := range byProject[proj] {
			idle := ui.HumanAge(a.Idle)
			switch {
			case !a.Eligible:
				ui.Item(os.Stdout, "◎", ui.Yellow, a.Name, ui.HumanBytes(a.Size), fmt.Sprintf("idle %s · %s", idle, a.Reason))
			default:
				eligibleTotal += a.Size
				ui.Item(os.Stdout, "✓", ui.Green, a.Name, ui.HumanBytes(a.Size), fmt.Sprintf("idle %s", idle))
			}
		}
	}

	if !*dryRun {
		eligibleTotal = purge.Execute(arts, *olderThan, log)
	}
	verb := "Freed"
	if *dryRun {
		verb = "Would free"
	}
	fmt.Printf("\n%s %s%s\n", verb, ui.HumanBytes(eligibleTotal), ui.Reset)
	return nil
}

func cmdWhitelist(args []string) error {
	wl, err := clean.LoadWhitelist()
	if err != nil {
		return err
	}
	fmt.Printf("Whitelist: %s\n", clean.WhitelistPath())
	if len(wl) == 0 {
		fmt.Println("  (vazia — nenhum caminho protegido além das regras internas)")
		fmt.Println("\nPara proteger um caminho, crie o arquivo com um caminho por linha:")
		fmt.Printf("  mkdir -p ~/.config/tatu && echo '~/Library/Caches/KeepMe' > %s\n", clean.WhitelistPath())
		return nil
	}
	for _, e := range wl {
		fmt.Printf("  %s\n", e)
	}
	fmt.Println("\nAlvos que conflitem com essas entradas são mantidos (nunca limpos).")
	return nil
}

func cmdHistory(args []string) error {
	fs := flag.NewFlagSet("history", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "saída JSON estável")
	fs.Parse(args)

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
			r.Time.Format("2006-01-02 15:04:05"), r.Mode, r.Action, humanSize(r.Bytes), r.Path)
	}
	return w.Flush()
}
