# tatu

Lib Go + CLI (`tatu`) + app de menu bar para limpeza segura do macOS.
Implementação 100% própria, sem código de terceiros.

## Estrutura

```
cmd/tatu/            CLI: clean, scan, status, history (com --json estável)
internal/core/      Segurança: pathguard, trash, operations.log
internal/scan/      Scanner concorrente com deadline e status partial/complete
internal/clean/     Targets de limpeza + plano revisável (dry-run)
internal/status/    Métricas read-only (disco, memória)
app/CleanBar/       App SwiftUI de menu bar (consome o CLI via JSON)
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
