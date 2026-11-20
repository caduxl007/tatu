<img align="right" src="assets/mascot.svg" width="168" alt="Mascote pixel art do tatu">

# tatu

Lib Go de limpeza segura do macOS + CLI (`tatu`) + app de menu bar.
Implementação 100% própria, sem código de terceiros, **zero dependências**
(stdlib pura — ADR-006).

## Instalação (CLI)

```sh
curl -fsSL https://raw.githubusercontent.com/caduxl007/tatu/main/install.sh | bash
```

Verificação de checksum **fail-closed** (mismatch aborta, nada é instalado),
só HTTPS, zero sudo (`~/.local/bin`). Pin de versão: `TATU_VERSION=v0.2.0`;
prefixo: `TATU_PREFIX=…`. Ou direto do release: baixe o binário em
[releases](https://github.com/caduxl007/tatu/releases) e confira o SHA-256.

O checksum prova integridade, não autoria (binário e checksum vêm da mesma
release). Para provar que o binário foi compilado pelo CI deste repositório
a partir da tag, verifique a attestation de proveniência:

```sh
gh attestation verify tatu-vX.Y.Z-darwin-arm64 --repo caduxl007/tatu
```

## Usando como lib

```sh
go get github.com/caduxl007/tatu
```

```go
import (
    "context"

    "github.com/caduxl007/tatu/clean"
    "github.com/caduxl007/tatu/core"
)

// Preview SEMPRE primeiro — é o contrato da lib
plan, err := clean.Plan(clean.DefaultTargets())
if err != nil {
    return err // whitelist ilegível = fail-closed
}
for _, it := range plan {
    // it.Size, it.Whitelisted, it.Error, it.ModTime
}

log, _ := core.NewOpLog() // ~/Library/Logs/tatu/operations.log
total, freed := clean.Execute(plan, true /*dry-run*/, log)
```

Embutindo sem depender de `$HOME` (app, serviço, testes):

```go
opts := clean.Options{
    HomeDir:       "/Users/foo",
    WhitelistPath: "/etc/myapp/whitelist",
    OlderThan:     30 * 24 * time.Hour, // só idle há 30d+
}
plan, _ := clean.PlanWithOpts(ctx, clean.DefaultTargets(), opts)
```

Superfícies: `clean` (caches), `purge` (artifacts de projeto),
`uninstall` (apps + leftovers com evidência exata), `status` (métricas
read-only + NDJSON watch), `scan` (medição com deadline), `core` (funil
de deleção — pathguard, Lixeira, oplog). As invariantes de segurança
vivem dentro da lib: **nenhum consumidor burla o pathguard ou a
whitelist fail-closed** (ADR-014).

## Estrutura

```
assets/              Mascote oficial em pixel art (SVG crispEdges + PNG transparente)
cmd/tatu/            CLI: clean, scan, status, history (com --json estável)
core/                Segurança: pathguard, trash, operations.log
scan/                Scanner concorrente com deadline e status partial/complete
clean/               Targets de limpeza + plano revisável (dry-run)
purge/               Artifacts rebuildáveis de projetos com proteções
uninstall/           Desinstalação de apps + leftovers com evidência exata
status/              Métricas read-only (disco, memória)
ui/                  Terminal TTY-aware (spinner, picker, mascote ANSI)
app/CleanBar/        App SwiftUI de menu bar (consome o CLI via JSON)
```

## Princípios de segurança

- Toda deleção passa pelo package `core`: validação de caminho + log.
- Fail-closed: caminho fora das raízes permitidas = recusado, não "melhor esforço".
- `--dry-run` antes de qualquer coisa destrutiva.
- `~/Library/Caches` etc. são apagados permanentes (rebuildáveis); alvos com `Trash: true` vão para a Lixeira.
- Scans têm deadline; resultado parcial nunca vira deleção silenciosa.
- Paths protegidos nunca tocados: `/System`, `/Library/Apple`, `/private/var/db/powerlog`, `/Library/Updates`.

## Uso

```sh
make build
./bin/tatu clean --dry-run             # SEMPRE preview primeiro (animado em TTY)
./bin/tatu clean --older-than 30d      # só o que está idle há mais de 30 dias
./bin/tatu purge --dry-run             # artifacts de projeto (node_modules…)
./bin/tatu purge --older-than 7d       # default 7d; --roots configura raízes
./bin/tatu uninstall --list            # apps + leftovers por bundle ID
./bin/tatu status --json               # para o app/UI
./bin/tatu whitelist                   # caminhos protegidos pelo usuário
./bin/tatu history                     # auditoria
```

## Roadmap

- [x] Alvos por app (Yarn, pnpm, Playwright, Chrome, Arc, Xcode DerivedData)
- [x] `uninstall` com leftover detection via bundle ID
- [x] Whitelist (`~/.config/tatu/whitelist`) com fail-closed
- [x] Watch mode (`status --watch` NDJSON) para o menu bar
- [ ] Helper privilegiado (SMAppService) para system caches
- [ ] Limpeza com exclusões (whitelist dentro do target)
