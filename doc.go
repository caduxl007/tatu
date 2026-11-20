// Package tatu é uma lib Go de limpeza segura do macOS: safe-delete com
// allowlist, uninstall por evidência de bundle, purge de artifacts e
// métricas read-only. Binário único, zero dependências externas.
//
// # Filosofia
//
// A lib deleta arquivos nas máquinas dos usuários; por isso as invariantes
// de segurança vivem DENTRO dos pacotes — nenhum consumidor (CLI, app de
// menu bar, embutidor) consegue burlá-las:
//
//   - toda deleção passa pelo funil em [github.com/caduxl007/tatu/core]
//     (pathguard allowlist + Lixeira + operations.log);
//   - a whitelist do usuário é carregada dentro de clean.Plan —
//     ilegível/malformada aborta a limpeza (fail-closed);
//   - matching de leftover é exato por bundle ID ou nome — nunca
//     vendor-prefix ou wildcard.
//
// # Começando
//
// Limpeza (preview antes de tudo — sempre):
//
//	plan, err := clean.Plan(clean.DefaultTargets())
//	// revise plan[i].Size / .Whitelisted / .Error
//	total, _ := clean.Execute(plan, /*dryRun*/ true, log)
//
// Com injeção (embutidores, sem depender de $HOME):
//
//	opts := clean.Options{
//	    HomeDir:       "/Users/foo",
//	    WhitelistPath: "/etc/myapp/whitelist",
//	    OlderThan:     30 * 24 * time.Hour,
//	}
//	plan, err := clean.PlanWithOpts(ctx, targets, opts)
//
// # Pacotes
//
//   - core: funil de deleção (pathguard, trash, oplog, sentinelas)
//   - clean: plano de limpeza de caches com whitelist e regras de idade
//   - scan: medição concorrente com deadline e status partial
//   - purge: artifacts rebuildáveis de projetos com proteções
//   - uninstall: desinstalação com leftovers por evidência exata
//   - status: métricas read-only e watch NDJSON
//   - ui: feedback de terminal (TTY-only; pipes ficam limpos)
//
// # Versionamento
//
// Módulo versionado por tags SemVer (v0.x = API instável). Ver
// docs/SAFETY.md para o contrato de segurança completo e
// docs/DECISIONS.md para as decisões de arquitetura.
package tatu
