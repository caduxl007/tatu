# TatuBar (menu bar app)

App SwiftUI (macOS 13+) que vive na barra de menus e consome o binário
`tatu` via JSON — o app nunca deleta nada por conta própria.

## Build & run

```sh
make install   # instala o binário tatu que o app procura
make app       # swift build + monta app/TatuBar/app/TatuBar.app
open app/TatuBar/app/TatuBar.app
```

Em dev, aponte o binário do repo sem instalar: `TATU_BIN=$PWD/bin/tatu`.
Sem `TATU_BIN`, o app usa o binário instalado mais recente entre
`~/.local/bin`, `/opt/homebrew/bin` e `/usr/local/bin` — reinstalar em
qualquer um deles passa a valer. Testes: `swift test` em `app/TatuBar`.

## Contrato com o CLI

- **Preview-first (ADR-003 na UI):** o botão de limpeza só existe depois
  do preview carregado, e `--yes` só é enviado após o `confirmationDialog`
  nativo — o app não tem como pular a revisão.
- **Live status:** `status --watch` NDJSON alimenta o header (disco/RAM).
- **Decoder:** `convertFromSnakeCase` (o CLI emite `dry_run`, `total_freed`…).
- Sem binário instalado, o app mostra como instalar em vez de falhar mudo.

## Distribuição (futuro)

Hoje: assinatura ad-hoc, uso local. Para distribuir: Developer ID +
notarização, e eventuais permissões (Full Disk Access) por fluxo, cada
uma pedida no momento de uso, nunca adiantada.
