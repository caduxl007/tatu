# TatuBar (menu bar app)

App SwiftUI (macOS 14+) que vive na barra de menus e consome o binário
`tatu` via JSON — o app nunca deleta nada por conta própria.

## Build & run

```sh
make install   # instala o binário tatu que o app procura
make app       # swift build + monta app/TatuBar/app/TatuBar.app
open app/TatuBar/app/TatuBar.app
```

Em dev (build de debug), aponte o binário do repo: `TATU_BIN=$PWD/bin/tatu`.
Em release, o app usa o primeiro binário CONFIÁVEL na ordem `~/.local/bin`,
`/opt/homebrew/bin`, `/usr/local/bin`: arquivo e pastas seus ou do root, sem
escrita para grupo/outros (ADR-028). `/opt/homebrew/bin` é gravável pelo
grupo admin e por isso não serve. Testes: `swift test` em `app/TatuBar`.

## Telas

Início (disco + o que volta com segurança) → Caches · Projetos · Apps
removidos · Histórico. Cada seção mostra a prévia do CLI e tem UMA ação,
com a consequência escrita na barra (apaga para sempre / vai para a
Lixeira). Atalhos: ⌘R atualiza, ⌘[ volta, Esc cancela a confirmação.

## Design

- **Liquid Glass (macOS 26)** só na camada de controle que flutua sobre o
  conteúdo — botões e barra de ação; listas e o medidor são conteúdo e
  nunca levam vidro. Tudo passa por `Glass.swift`: compila o vidro de
  verdade com o SDK do macOS 26 (Xcode 26, `#if compiler(>=6.2)`) e cai
  num fallback de material em SDKs/sistemas anteriores.
- **Carapaça:** o medidor de disco tem as 9 cintas do tatu-galinha — casco
  = usado, placas claras = recuperável, trilho = livre.
- **Paleta do mascote** (`Theme.swift`): ferrugem para ações permanentes,
  ardósia para as reversíveis (Lixeira). Texto usa cores do sistema.
- **Confirmação inline:** o botão principal vira [Cancelar | Confirmar]
  (morph de vidro); confirmar só arma após 0,6 s e expira em 10 s.

## Contrato com o CLI

- **Preview-first e prévia fresca (ADR-018):** `--yes` só sai com uma
  prévia de menos de 5 min, confirmada na barra. Prévia velha vira o botão
  "Atualizar prévia".
- **Desempenho:** prévias em cache em memória e em
  `~/Library/Caches/TatuBar/previews` (pintam na hora ao abrir; chegam
  velhas, então re-medem em segundo plano e nunca autorizam ação); só o que
  passou de 10 min é re-medido; seções em paralelo; nenhum processo
  persistente.
- **Decoder:** `convertFromSnakeCase`; arrays `null` do Go viram vazios.
  `Tests/TatuBarTests/Fixtures` são saídas reais do CLI — mudou o JSON,
  quebra o teste.
- Erro do CLI aparece com a mensagem dele (stderr), não como "falhou".
- Sem binário instalado, o app mostra como instalar em vez de falhar mudo.

## Screenshots em dev

Só em build de debug: `TATU_BAR_PREVIEW=<home|caches|projects|orphans|history|confirm|missing>`
`TATU_BAR_SCHEME=<light|dark>` `TATU_BAR_SHOT=/caminho.png` abre a tela
numa janela fora da área visível, espera os dados e salva a captura.

## Distribuição (futuro)

Hoje: assinatura ad-hoc, uso local. Para distribuir: Developer ID +
notarização, e eventuais permissões (Full Disk Access) por fluxo, cada
uma pedida no momento de uso, nunca adiantada.
