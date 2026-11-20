// Command tatu é o CLI que expõe a lib. O app de menu bar
// consome este binário via JSON.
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

// Version é atualizado no release (ldflags -X).
var Version = "dev"

// encodeThen escreve o JSON e só então reporta falha do oplog.
func encodeThen(log *core.OpLog, v any) error {
	if err := json.NewEncoder(os.Stdout).Encode(v); err != nil {
		return err
	}
	return oplogErr(log)
}

// oplogErr: a operação aconteceu, mas o operations.log falhou — avisa com
// erro (código de saída ≠ 0) em vez de seguir calado (regra 9).
func oplogErr(log *core.OpLog) error {
	if err := log.Err(); err != nil {
		return fmt.Errorf("a operação foi executada, mas o operations.log falhou (histórico incompleto): %w", err)
	}
	return nil
}

// noArgs recusa argumento solto. O pacote flag PARA no primeiro argumento
// que não é flag: em `tatu purge --yes ~/code --dry-run` o --dry-run era
// ignorado e a limpeza rodava de verdade.
func noArgs(fs *flag.FlagSet, cmd string) error {
	if fs.NArg() == 0 {
		return nil
	}
	return fmt.Errorf("%s: argumento inesperado %q — flags vêm sem valores soltos (ex.: --older-than 30d), e tudo depois dele seria ignorado, inclusive --dry-run", cmd, fs.Arg(0))
}

// confirmReal é o portão de modo real (regra 1 / ADR-003) de TODO comando
// destrutivo: --dry-run e --yes passam direto; sem TTY recusa; num TTY só
// "SIM" exato confirma.
//
// preview imprime o que será afetado IMEDIATAMENTE antes do prompt (regra 1:
// ninguém confirma às cegas); devolve true se houve prompt — quem chamou
// não precisa listar de novo.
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

// confirmGate é confirmReal com entrada/saída injetadas. Lê a LINHA
// inteira: fmt.Scanln lia só a primeira palavra e "SIM lixo" confirmava.
func confirmGate(in io.Reader, tty bool, out io.Writer, cmd, prompt string, dryRun, yes bool) error {
	if dryRun || yes {
		return nil
	}
	if !tty {
		return fmt.Errorf("%s: modo real exige --yes (ou --dry-run para preview). Revise o preview antes", cmd)
	}
	fmt.Fprintf(out, "%s\nConfirmar? [digite SIM] ", prompt)
	line, _ := bufio.NewReader(in).ReadString('\n')
	if strings.TrimSpace(line) != "SIM" {
		return fmt.Errorf("%s: abortado pelo usuário", cmd)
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

// durationFlag é flag.Value que aceita as unidades da stdlib (ns…h) MAIS
// "d" (dias) e "w" (semanas), que o time.ParseDuration não suporta — os
// exemplos de --older-than 30d não podiam parsear de outra forma.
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
			return fmt.Errorf("duração inválida %q (unidades: s, m, h, d, w — ex.: 30d)", v)
		}
		*d = durationFlag(parsed)
		return nil
	}
	// multiplicar time.Duration×time.Duration é ns×ns e OVERFLOWA:
	// parseamos a contagem inteira e multiplicamos uma vez só.
	count, err := strconv.Atoi(n)
	if err != nil || count < 0 {
		return fmt.Errorf("duração inválida %q (ex.: 30d, 2w)", v)
	}
	*d = durationFlag(time.Duration(count) * unit)
	return nil
}

// printPurgeArtifacts lista por projeto (✓ elegível, ◎ fica e por quê) e
// devolve o total elegível.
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

// printUninstallPlan: o bundle e, com --with-data, CADA leftover que vai
// junto (o usuário confirma vendo o que sai, não só o nome do app).
func printUninstallPlan(w io.Writer, p *uninstall.Plan) {
	if p.Refusal != "" {
		fmt.Fprintf(w, "  ✗ %s — %s\n", ui.Safe(p.App.Name), ui.Safe(p.Refusal))
		return
	}
	fmt.Fprintf(w, "  → %-28s %12s  %s\n", ui.Safe(p.App.Name), ui.HumanBytes(p.BundleBytes), ui.Safe(ui.TrimHome(p.App.Path)))
	if !p.WithData {
		if len(p.Leftovers) > 0 {
			fmt.Fprintf(w, "    (%d leftovers ficam — use --with-data para incluí-los)\n", len(p.Leftovers))
		}
		return
	}
	for _, lo := range p.Leftovers {
		fmt.Fprintf(w, "    → %-10s %12s  %s\n", lo.Kind, ui.HumanBytes(lo.Size), ui.Safe(ui.TrimHome(lo.Path)))
	}
}

// printCleanPlan lista o plano por seção (o que entra, o que fica e por quê).
func printCleanPlan(w io.Writer, plan []clean.PlanItem, olderThan time.Duration, mode string) {
	if ui.IsTTY(w) {
		fmt.Fprintf(w, "\033[1mClean — %s\033[0m\n", mode)
	} else {
		fmt.Fprintf(w, "Clean — %s\n", mode)
	}
	if olderThan > 0 {
		fmt.Fprintf(w, "%s(regra de idade: idle há mais de %s)%s\n", ui.Dim, durString(olderThan), ui.Reset)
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

// minPurgeAge: abaixo disso o purge apagaria artifacts de projetos em uso.
const minPurgeAge = 24 * time.Hour

// planTotal soma os bytes elegíveis (não recusados/whitelisted) do plano.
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
	dryRun := fs.Bool("dry-run", false, "apenas prevê, não deleta")
	yes := fs.Bool("yes", false, "confirma a limpeza real (obrigatória sem --dry-run)")
	var olderThan durationFlag
	fs.Var(&olderThan, "older-than", "só limpa o que está idle há mais de DURAÇÃO (ex.: 30d, 2w); default = tudo")
	asJSON := fs.Bool("json", false, "saída JSON estável")
	fs.Parse(args)
	if err := noArgs(fs, "clean"); err != nil {
		return err
	}

	targets := clean.DefaultTargets()

	// Medição com feedback ao vivo (TTY): spinner + running totals.
	sp := ui.NewSpinner(os.Stderr, "Carregando whitelist…")
	plan, err := clean.PlanWithOpts(context.Background(), targets, clean.Options{
		OlderThan: time.Duration(olderThan),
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

	// Portão de confirmação DEPOIS do plano: o usuário confirma vendo o
	// que será afetado (e a whitelist já validada — fail-closed primeiro).
	previewed, err := confirmReal("clean", fmt.Sprintf("⚠  Isso vai DELETAR os itens acima (%s no total), sem passar pela Lixeira.", ui.HumanBytes(planTotal(plan))), *dryRun, *yes,
		func(w io.Writer) { printCleanPlan(w, plan, time.Duration(olderThan), "VAI REMOVER") })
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
		fmt.Fprintf(w, "  %12s\t%s%s\t%d files\n", humanSize(e.Size), ui.Safe(e.Name), marker, e.Files)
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
	if err := noArgs(fs, "status"); err != nil {
		return err
	}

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
		fmt.Fprintf(os.Stderr, "  warn: %s\n", ui.Safe(fmt.Sprint(e)))
	}
	return nil
}

func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	list := fs.Bool("list", false, "lista apps instalados")
	bundle := fs.String("bundle", "", "bundle ID do app a desinstalar")
	withData := fs.Bool("with-data", false, "remove também dados pessoais (prefs, Application Support)")
	leftovers := fs.Bool("leftovers", false, "limpa leftovers de apps JÁ desinstalados (órfãos)")
	dryRun := fs.Bool("dry-run", false, "apenas prevê")
	yes := fs.Bool("yes", false, "confirma execução real")
	asJSON := fs.Bool("json", false, "saída JSON estável")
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
		fmt.Fprintln(w, "Apps instalados:")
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

// runInteractiveUninstall é o fluxo do picker: seleciona apps → revisa →
// confirma → executa em batch. Exige TTY (o Select recusa pipe).
func runInteractiveUninstall(withData, dryRun, yes, asJSON bool) error {
	apps := uninstall.ListApps()
	if len(apps) == 0 {
		fmt.Println("Nenhum app encontrado nas raízes:", strings.Join(uninstall.AppsRoots, ", "))
		return nil
	}
	items := make([]ui.SelectItem, len(apps))
	for i, a := range apps {
		hint := ""
		if a.Running {
			hint = "rodando — feche antes"
		}
		items[i] = ui.SelectItem{
			Label:    a.Name,
			Right:    ui.HumanBytes(a.Size),
			Detail:   a.BundleID,
			Disabled: a.Running,
			Hint:     hint,
		}
	}
	res, err := ui.Select(os.Stdout, "Uninstall — selecione os apps", items)
	if err != nil {
		return err
	}
	if res.Aborted || len(res.Selected) == 0 {
		fmt.Println("Nada selecionado.")
		return nil
	}
	var ids []string
	for _, i := range res.Selected {
		ids = append(ids, apps[i].BundleID)
	}
	// reusa a listagem do picker: sem segundo scan entre enter e confirmação
	pm := uninstall.PlanMultiOfApps(apps, ids, withData)
	return runBatch(pm, dryRun, yes, asJSON)
}

// runBatch revisa e executa um plano múltiplo.
func runBatch(pm *uninstall.PlanMulti, dryRun, yes, asJSON bool) error {
	var names []string
	for _, p := range pm.Plans {
		names = append(names, p.App.Name)
	}
	if _, err := confirmReal("uninstall", fmt.Sprintf("⚠  Desinstalar %d app(s): %s — bundles e dados selecionados vão para a Lixeira.", len(names), ui.Safe(strings.Join(names, ", "))), dryRun, yes,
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
			note = "dados pessoais mantidos: outra cópia do app continua instalada"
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
		mode = "EXECUTADO"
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

// runOrphans detecta e limpa leftovers de apps já desinstalados.
func runOrphans(dryRun, yes, asJSON bool) error {
	sp := ui.NewSpinner(os.Stderr, "Procurando leftovers órfãos…")
	orphans := uninstall.FindOrphans()
	if !asJSON {
		if len(orphans) == 0 {
			sp.Success("nenhum leftover órfão encontrado")
			return nil
		}
		sp.Success(fmt.Sprintf("%d leftovers órfãos", len(orphans)))
	} else {
		sp.Stop()
	}

	previewed, err := confirmReal("uninstall --leftovers", fmt.Sprintf("⚠  Mover os %d leftovers acima para a Lixeira?", len(orphans)), dryRun, yes,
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
	if _, err := confirmReal("uninstall", fmt.Sprintf("⚠  Desinstalar %s (%s) — vai para a Lixeira.", ui.Safe(plan.App.Name), ui.Safe(plan.App.BundleID)), dryRun, yes,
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
		mode = "EXECUTADO"
	}
	fmt.Fprintf(w, "Uninstall %s — %s\n\n", ui.Safe(plan.App.Name), mode)
	fmt.Fprintf(w, "  Bundle → Lixeira              %12s\t%s\n", humanSize(plan.BundleBytes), ui.Safe(plan.App.Path))
	for _, lo := range plan.Leftovers {
		action := "mantido (use --with-data)"
		if withData {
			action = "removido → Lixeira"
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
	dryRun := fs.Bool("dry-run", false, "apenas prevê, não deleta")
	yes := fs.Bool("yes", false, "confirma execução real")
	var olderThan durationFlag = durationFlag(7 * 24 * time.Hour)
	fs.Var(&olderThan, "older-than", "só purge o que está idle há mais de DURAÇÃO (default 7d; aceita 30d, 2w)")
	asJSON := fs.Bool("json", false, "saída JSON estável")
	roots := fs.Bool("roots", false, "mostra as raízes escaneadas e como configurar")
	fs.Parse(args)
	if err := noArgs(fs, "purge"); err != nil {
		return err
	}
	// a idade é a proteção de projeto ATIVO: purge apaga para sempre
	if time.Duration(olderThan) < minPurgeAge {
		return fmt.Errorf("purge: --older-than abaixo do mínimo de %s (%s desligaria a proteção de projetos em uso)", durString(minPurgeAge), durString(time.Duration(olderThan)))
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
		fmt.Println("\nPresente e legível, o arquivo substitui as raízes default (um caminho por linha, # comentário).")
		return nil
	}

	sp := ui.NewSpinner(os.Stderr, "Descobrindo artifacts…")
	arts, err := purge.Discover(context.Background(), time.Duration(olderThan), func(root string, found int) {
		if *asJSON {
			return
		}
		sp.Update("Escaneando " + ui.TrimHome(root))
		sp.Detail(fmt.Sprintf("%d artifacts", found))
	})
	sp.Stop()
	if err != nil {
		if !*asJSON {
			switch {
			case errors.Is(err, purge.ErrUnsafeRoot):
				sp.Fail("raiz de purge insegura — purge abortado (fail-closed); veja `tatu purge --roots`")
			case errors.Is(err, purge.ErrRootsUnreadable):
				sp.Fail("roots ilegíveis — purge abortado (fail-closed)")
			default:
				sp.Fail("purge abortado")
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
	previewed, err := confirmReal("purge", fmt.Sprintf("⚠  Isso vai DELETAR PERMANENTEMENTE os artifacts ✓ acima (%s, idle > %s).", ui.HumanBytes(eligibleBytes), durString(time.Duration(olderThan))), *dryRun, *yes,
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
		var runErr error
		if !*dryRun {
			total = purge.Execute(arts, time.Duration(olderThan), log)
		}
		out := struct {
			DryRun    bool             `json:"dry_run"`
			OlderThan string           `json:"older_than"`
			Artifacts []purge.Artifact `json:"artifacts"`
			Total     int64            `json:"total"`
			Error     string           `json:"error,omitempty"`
		}{*dryRun, durString(time.Duration(olderThan)), arts, total, errToMsg(runErr)}
		return encodeThen(log, out)
	}

	mode := "PREVIEW (dry-run)"
	if !*dryRun {
		mode = "EXECUTADO"
	}
	fmt.Printf("\033[1mPurge — %s\033[0m %s(idle > %s)%s\n", mode, ui.Dim, durString(time.Duration(olderThan)), ui.Reset)
	if len(arts) == 0 {
		fmt.Printf("  · nenhum artifact encontrado nas raízes configuradas\n")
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
	if len(args) > 0 { // só mostra; editar é no arquivo (não finge que "add" funciona)
		return fmt.Errorf("whitelist: argumento inesperado %q — edite %s (um caminho por linha)", args[0], clean.WhitelistPath())
	}
	wl, err := clean.LoadWhitelist()
	if err != nil {
		return err
	}
	fmt.Printf("Whitelist: %s\n", clean.WhitelistPath())
	if len(wl.Entries) == 0 {
		fmt.Println("  (vazia — nenhum caminho protegido além das regras internas)")
		fmt.Println("\nPara proteger um caminho, crie o arquivo com um caminho por linha:")
		fmt.Printf("  mkdir -p ~/.config/tatu && echo '~/Library/Caches/KeepMe' > %s\n", clean.WhitelistPath())
		return nil
	}
	for _, e := range wl.Entries {
		fmt.Printf("  %s\n", ui.Safe(e))
	}
	fmt.Println("\nAlvos que conflitem com essas entradas são mantidos (nunca limpos).")
	return nil
}

func cmdHistory(args []string) error {
	fs := flag.NewFlagSet("history", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "saída JSON estável")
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
