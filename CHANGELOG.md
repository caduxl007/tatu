# Changelog

Formato: [Keep a Changelog](https://keepachangelog.com/pt-BR/1.1.0/) ·
Versionamento: [SemVer](https://semver.org/lang/pt-BR/). Data: ISO 8601.

## [Unreleased]

### Security
- `purge`: a detecção de chave dentro do artifact diferenciava maiúsculas
  (`ID_RSA`, `.PEM` passavam) e ignorava `.p12`, `.jks`, `.keystore`,
  `.ppk`, `.p8`, `.mobileprovision` e variantes como `id_ed25519_sk`.
- App de menu bar: escolhia o binário `tatu` "mais recente" entre três
  pastas — um binário plantado com data forjada em `/opt/homebrew/bin`
  (gravável pelo grupo admin) venceria e rodaria com `--yes`. Agora a
  ordem é fixa e só vale binário cujo arquivo e pasta só você (ou o root)
  pode alterar; `TATU_BIN` só em build de debug (ADR-028).
- CLI: nomes de app (o nome do arquivo `.app`), bundle IDs e caminhos eram
  impressos crus — um nome com `ESC[2J`/CR repintava a listagem e o prompt
  de confirmação. Caracteres de controle viram `?` (`ui.Safe`), e cores só
  saem em terminal (pipe/arquivo recebem texto puro).
- Funil do clean e symlinks: o funil validava o caminho com `~` expandido
  e apagava a string crua (relativa ao cwd); uma raiz permitida que fosse
  symlink (`~/Library/Logs -> ~`) alargava a allowlist ao home inteiro; e
  um alvo cuja pasta é symlink tinha prévia ≠ ação. Os três são recusados.
- `uninstall`: a detecção de app aberto falhava aberta — processo rodando
  de dentro do bundle com outro nome (helper, login item), app sem
  `CFBundleExecutable` ou `ps` indisponível contavam como "fechado". Agora
  qualquer processo de dentro do bundle conta, e lista indisponível
  recusa. Na máquina real: Claude e OpenBot abertos passaram a ser vistos.
  O `--bundle` também ganhou o sibling guard do modo em lote.
- `clean`: o alvo `user-logs` (`~/Library/Logs`) apagava
  `~/Library/Logs/tatu` — o operations.log. Toda limpeza real zerava o
  histórico de auditoria, e as escritas seguintes falhavam em silêncio. O
  diretório do log agora é intocável (ADR-027).
- Oplog verdadeiro (regra 9): falha de escrita encerra o comando com erro
  em vez de ser engolida; filho recusado no meio de um alvo não esconde o
  que já foi apagado; exclusão do purge interrompida no meio é registrada
  como `partial`, nunca como "mantido". Log em 0600.
- Scan parcial nunca decide deleção (regra 8): uma subpasta ilegível fazia
  o purge julgar idade/tamanho só pela parte legível (elegível, depois
  exclusão pela metade) e o `clean --older-than` também. O scan agora
  marca `partial` e o item fica.
- `purge`: pasta com nome genérico (`build`, `dist`, `target`, `vendor`)
  sem arquivo de projeto ao lado (ex.: pacote Go `internal/build`) era
  elegível, e arquivo novo não commitado nem ignorado dentro do artifact
  não era protegido. Agora os dois ficam; num repo, só o que o projeto
  ignora é elegível (ADR-026).
- `purge`: a área permitida era uma lista de proibições — `/Applications`
  (node_modules de apps Electron), `/opt/homebrew`, `/Users/Shared` e
  `~/Documents` inteiro eram raízes válidas. Agora só o home (menos as
  pastas-padrão inteiras) e subpastas de volumes externos, e nunca dentro
  de um `.app` (ADR-025).
- Whitelist: a execução não a relia (entrada adicionada entre a prévia e
  o SIM, ou `PlanItem` montado por embutidor, não protegia nada) e um
  symlink quebrado no lugar do arquivo contava como "sem whitelist". Agora
  a execução relê e, se ilegível, não apaga nada; symlink quebrado falha
  fechado.
- `HOME` ausente, relativo, `/` ou inexistente: a allowlist virava
  `/Library/*` do sistema e a whitelist um caminho relativo (vazia em
  silêncio). Agora o plano falha e toda validação recusa
  (`core.SafeHome`, `ErrUnsafeHome`).
- CLI: a confirmação interativa vinha ANTES da lista — `clean` dizia "vai
  DELETAR os itens acima" sem nada acima, e `purge`/`--leftovers` só
  listavam depois do SIM. Agora clean, purge, uninstall (com cada leftover
  do `--with-data`) e `--leftovers` mostram o que será afetado e só então
  pedem confirmação (regra 1).
- `purge --older-than` aceitava `0s` e valores negativos (`-24h`), o que
  desligava a proteção de idade e tornava elegível até projeto em uso.
  Durações negativas são recusadas em todos os comandos e o purge exige
  no mínimo 1 dia.
- Distribuição: o `checksums.txt` do CI tinha o prefixo `dist/` e o
  instalador nunca achava a entrada — instalar via `curl | bash` sempre
  falhava. Release agora sai de `scripts/release.sh`, com teste de ponta a
  ponta do instalador no CI; ações fixadas por SHA; `gh release create` no
  lugar de ação de terceiros; attestation de proveniência; Go 1.26 (fecha
  2 CVEs da stdlib, um no parser de XML usado no `Info.plist`) com
  `govulncheck`. Instalador só por HTTPS, versão validada e imune a
  download interrompido (ADR-024).
- `uninstall --leftovers`: dados de apps INSTALADOS eram marcados como
  órfãos (apps do Setapp, apps de iOS no Mac, bundle ID com outra caixa,
  dados compartilhados do fabricante, preferências que não são de app).
  Inventário agora inclui subpastas, apps de iOS e o Spotlight; IDs sem
  caixa; Preferences fora da busca (ADR-023). Na máquina real: 45 → 12.
- App de menu bar: prévia restaurada do disco autorizava ação se o app
  fosse reaberto em menos de 5 min, e a prévia salva de Projetos não
  guardava a idade — 90 dias na tela, `purge --yes --older-than 7d` na
  ação. Agora só prévia medida nesta execução, com os argumentos atuais,
  libera o botão; resultados superados são descartados (ADR-022).
- `uninstall`: o leitor do `Info.plist` ignorava aninhamento — um
  `CFBundleIdentifier` dentro de `NSExtension` vencia o do topo e o
  `--with-data` mirava os dados de OUTRO app. Só o dict raiz conta agora.
- `purge` e whitelist: o APFS não diferencia maiúsculas, mas as guardas
  comparavam strings — `~/library/...` passava pelo bloqueio de
  `~/Library` (apagando dados de apps para sempre), o home em outra caixa
  virava raiz de purge, e a entrada `~/Library/Caches/yarn` não protegia o
  `Yarn`. Proteções agora comparam sem caixa e por identidade de arquivo
  (ADR-021, regra 13).
- Distribuição: módulo Go, `install.sh`, README e o comando de instalação
  do app apontavam para `github.com/cadu/tatu` — conta de OUTRA pessoa.
  Tudo passa a `github.com/caduxl007/tatu`, com teste que trava a
  consistência (ADR-020). **Breaking** para quem importa a lib.
- CLI: um argumento solto fazia as flags seguintes serem IGNORADAS — em
  `tatu purge --yes ~/code --dry-run` o `--dry-run` sumia e o purge rodava
  de verdade. Argumento inesperado agora é recusado em clean, purge,
  uninstall, history, status e whitelist (que fingia aceitar `add`).
- `purge`: a checagem de arquivos versionados (ADR-017) rodava `git` com a
  configuração do repo analisado — um `core.fsmonitor` malicioso num
  projeto baixado executava código em qualquer `tatu purge` (inclusive
  `--dry-run` e a prévia automática do app). O git agora roda com fsmonitor
  e hooks desligados e sem `GIT_*` herdado (ADR-019).
- `uninstall`: bundle ID ou nome de app hostil (`../../Documents`, `..`,
  vazio) virava caminho de leftover — `--with-data` podia mandar
  `~/Documents` ou `~/Library` inteiros para a Lixeira. Agora esses apps
  são recusados com causa, e `Execute` revalida bundle e cada leftover
  contra a evidência exata antes de mover qualquer coisa (ADR-015).
- `uninstall`: `Execute` re-checa no limite da ação se o app passou a
  rodar depois do plano (picker/prompt SIM) e se bundle ID e nome do plano
  conferem com o bundle no disco. `uninstall --leftovers` revalida cada
  órfão com o mesmo predicado da busca: caminho forjado, `com.apple.*`,
  helper ou app reinstalado desde o preview ficam (também no dry-run).
- CLI: a confirmação lia só a primeira palavra (`fmt.Scanln`), então
  "SIM lixo" confirmava. Agora os 5 comandos destrutivos usam um único
  portão que exige a linha exatamente `SIM`.
- `purge`: `core.PurgeRemove` apagava qualquer diretório fora dos
  prefixos SIP — inclusive o próprio home. Agora só aceita diretório real
  com nome de artifact (`node_modules`, `target`…), fora de `~/Library` e
  que não seja o home nem ancestral dele. `purge.Execute` só apaga dentro
  das raízes ativas e registra cada recusa no oplog (ADR-016).
- `purge`: artifact com arquivo versionado no repo do projeto (`dist/`
  commitado de GitHub Action, `vendor/` commitado) era apagado
  permanentemente — `.git` só protegia repo aninhado. Agora fica
  protegido; git indisponível ou com erro também protege (ADR-017).
- `purge`: `~/.config/tatu/purge_roots` com `~`, `/`, ancestral do home,
  `~/Library…` ou caminho relativo aborta o purge (`ErrUnsafeRoot`) em
  vez de varrer `~/Library`/`~/Documents` atrás de `build`/`dist`.

### Added
- App de menu bar redesenhado: navegação Início → Caches · Projetos ·
  Apps removidos · Histórico; `purge` e `uninstall --leftovers` no app,
  cada um com prévia, consequência escrita e confirmação inline em dois
  passos (só com prévia de menos de 5 min — ADR-018); histórico de
  operações dentro do app (prévias escondidas por padrão); medidor de
  disco "carapaça"; Liquid Glass no macOS 26 com fallback de material;
  claro/escuro, Reduce Motion, VoiceOver e atalhos (⌘R, ⌘[, Esc).
- `purge.ExecuteRoots` (lib): executa contra as mesmas raízes injetadas
  em `DiscoverRoots`; `core.ValidatePurgeRoot`, `core.PurgeArtifactNames`.

### Changed
- App de menu bar: abre instantâneo (prévias em cache, inclusive entre
  execuções) e só re-mede o que passou de 10 min, em paralelo; sem
  processo persistente (`status --watch` saiu: RAM não é algo que o tatu
  limpa). Requer macOS 14+.
- `uninstall --leftovers` ~9x mais rápido (10,9s → 1,2s numa máquina
  real): o inventário de apps instalados só lê Info.plist, sem medir
  bundles nem listar processos.

### Fixed
- App de menu bar: ⌘R durante a ação da seção media o meio da operação e
  marcava a prévia como fresca; o botão não virava "Atualizar prévia" ao
  vencer os 5 min sem interação; dias iguais de anos diferentes colidiam
  no histórico. Histórico decodificado fora da thread principal e agrupado
  só quando os dados mudam.
- App de menu bar: o timeout do CLI só mandava SIGTERM e depois esperava a
  saída sem limite — processo que ignora TERM ou neto segurando a saída
  travava o app em "Limpando…". Agora escala para SIGKILL e a espera tem
  prazo.
- `scan`: o prazo do `Tree` não valia dentro dos walks já iniciados (uma
  montagem de rede travada segurava o scan para sempre, contra o ADR-005).
- `clean`: reivindicação de subpasta só valia para filhos diretos — um
  alvo em `Caches/Google/Chrome` seria apagado junto com `Google/` pelo
  alvo amplo (latente: nenhum alvo padrão é aninhado assim).
- `status --watch`: com coleta mais lenta que o intervalo, podia emitir
  mais um snapshot depois de cancelado (teste intermitente no CI).
- App de menu bar: procurava `/usr/local/bin/tatu` primeiro, mas os
  instaladores escrevem em `~/.local/bin` — um binário antigo esquecido
  em `/usr/local/bin` vencia para sempre. Agora usa o instalado mais
  recente (`TATU_BIN` continua tendo prioridade).
- `clean`: target com `Trash: true` movia a raiz inteira para a Lixeira —
  levando subtrees de targets mais específicos (com regras próprias) e
  ignorando `--older-than` por filho (o preview previa X, a ação liberava
  0 ou tudo). Agora manda para a Lixeira os filhos elegíveis, um a um,
  pelo funil (`core.TrashCleanPathIn`), e preserva o diretório — igual ao
  modo permanente. Nenhum target padrão usa `Trash` hoje.
- `clean`: o oplog registrava os targets como `/Library/Caches/…` (sem o
  home) — `tatu history` mostrava caminhos errados desde o início. Com
  `Options.HomeDir`, o plano validava contra o `$HOME` do processo e a
  execução contra o home injetado (preview ≠ ação); agora plano, execução
  e oplog usam o mesmo home.
- Lixeira: itens com o mesmo nome movidos no mesmo milissegundo (leftovers
  `Caches/<id>`, `WebKit/<id>`, `Containers/<id>`…) colidiam no nome com
  timestamp — o uninstall `--with-data` parava no meio com "file exists"
  e arquivos SOBRESCREVIAM o item anterior já na Lixeira. Agora o nome é
  reservado atomicamente e nunca sobrescreve.
- Picker interativo: q/Esc/Ctrl-C/Ctrl-D agora ABORTAM de verdade — antes
  confirmavam a seleção marcada (risco de desinstalação não intencionada).
- `--older-than 30d`/`2w` falhava no parse (flag.Duration não aceita `d`):
  flag própria com dias/semanas, sem overflow de multiplicação.
- App de menu bar: decoder JSON com convertFromSnakeCase (dry_run etc.
  nunca decodavam) e leitura do pipe antes do wait (deadlock >64KB).
- Funil fechado para uso como lib: `clean.Execute` revalida cada item
  contra a allowlist no limite da ação; deleção de filhos passou para
  `core.RemoveCleanPathIn`; `core.PurgeRemove` recusa caminho
  vazio/raiz/protegido.
- `Options.HomeDir` propagado de ponta a ponta (whitelist, pathguard,
  Lixeira, oplog) — antes só expandia os targets.
- Confirmação do clean agora acontece DEPOIS do plano (usuário vê os
  totais; whitelist validada antes do gate).
- `purge --json`: `dry_run` voltou a ser bool (era string).
- Memória: page size lido do cabeçalho do vm_stat (Intel 4KB não é mais
  multiplicado por 4x); coletores usam CommandContext.
- PlanMultiOfApps: cópias duplicadas preferem a que não está rodando;
  bundle ausente vira plano recusado visível (não skip mudo).
- Proteções do purge: .git como arquivo (worktree/submodule) conta como
  repo; chaves verificadas também no subnível imediato.
- `--older-than` no clean mede em um walk só (antes: walk completo +
  refiltro = I/O dobrado); FindOrphans usa o inventário paralelo.

### Added
- Mascote oficial em pixel art (`assets/mascot.svg` vetorial `crispEdges` sem
  blur + `assets/mascot.png` 640×640 transparente) aplicado no `README.md`, e
  versão mini em half-blocks ANSI TrueColor para o terminal (`ui.Mascot`,
  `ui.Banner`, `tatu version` e `tatu help`). TTY-only e respeita `NO_COLOR`:
  pipes e scripts continuam recebendo texto puro.
- Lib pública: pacotes `internal/*` movidos para layout importável
  (`github.com/caduxl007/tatu/{core,clean,scan,status,uninstall,purge,ui}`),
  com API de embutidor — `context.Context` em operações longas (parcial
  honesto ao cancelar), injeção sem ambiente (`Options.HomeDir`,
  `Options.WhitelistPath`, `purge.DiscoverRoots`,
  `uninstall.ListAppsInRoots`, `core.NewOpLogAt`) e erros sentinelas
  (`clean.ErrWhitelistUnreadable`, `purge.ErrRootsUnreadable`,
  `uninstall.ErrAppNotFound`). Invariantes de segurança permanecem
  dentro da lib (ADR-014). doc.go por pacote + examples executáveis.
- `tatu uninstall` interativo: picker multi-seleção com busca (setas/j/k,
  espaço marca, `a` todas, `/` busca, enter revisa) e execução em batch.
  Sem TTY recusa com causa e próxima ação.
- Sibling guard: com `--with-data`, apps com outra cópia instalada
  mantêm os dados pessoais (nota no resultado).
- `tatu uninstall --leftovers`: limpa leftovers de apps já desinstalados.
  Guardas anti-falso-positivo: `com.apple.*` nunca, helpers/updaters
  fora, installed-prefix guard (prefixo de bundle instalado protege o
  candidato), matching exato, ≥3 labels. Tudo para a Lixeira.

### Changed
- Projeto renomeado de clean-my-mac para **tatu** (ADR-012): binário
  `cmm` → `tatu`, módulo `github.com/caduxl007/tatu`, config em
  `~/.config/tatu/` (whitelist, purge_roots), oplog em
  `~/Library/Logs/tatu/operations.log`, chave do app `TatuBinaryPath`.
  Sem migração dos caminhos antigos: não havia usuários.

### Added
- UX de terminal: spinner animado com running totals durante
  a medição ("Medindo Yarn cache… 12.3GB · 45k files"), saída agrupada em
  seções (➤ Developer tools / Browsers / User essentials / Logs) com
  ✓/◎/✗ e idles. TTY-aware: pipe/JSON continua limpo; spinner em stderr.
- Regras de idade: `tatu clean --older-than 30d` limpa só o que está idle
  há mais de 30 dias (idade = atividade mais recente dentro do subtree).
  Preview e deleção compartilham o predicado; idade re-checada no limite
  da deleção.
- `tatu purge`: encontra artifacts rebuildáveis (node_modules, target,
  dist, .next…) com `--older-than` (default 7d). Proteções: `.git`
  aninhado, chaves de deploy, idade não verificável = nunca elegível.
  Deleção via `core.PurgeRemove` (funil + oplog). Raízes configuráveis em
  `~/.config/tatu/purge_roots`; `tatu purge --roots` mostra a config.
- `scan.Entry.ModTime`: atividade mais recente vista no subtree.
- `tatu status --watch [--interval 2s]`: stream NDJSON contínuo (uma linha
  JSON por snapshot) para o app de menu bar. Hostname cacheado (collector
  quente), intervalo clampado em 250ms mínimo, Ctrl-C encerra limpo.
  Um collector que falha vira `collect_errors` no snapshot — o stream continua.
- `tatu uninstall`: desinstalação com leftover detection por evidência exata.
  - `--list` enumera apps instalados (bundle ID, tamanho, running).
  - `--bundle <id> [--dry-run] [--with-data] [--yes]`: bundle vai para a
    Lixeira; dados pessoais (prefs, Application Support) mantidos por padrão.
  - Matching exato por bundle ID ou nome exato do app — nunca vendor-prefix
    ou wildcard; vizinhos com prefixo comum (`.beta`, `.helper`) NÃO casam.
  - App em execução é recusado (pgrep -x, match literal); app sem
    Info.plist não é desinstalável; Group Containers fora do escopo.
  - Info.plist lido via `plutil -convert xml1` + decoder XML sequencial
    (nunca parsear `plutil -p`, que não é API estável entre versões do macOS).
- Targets por app priorizados por uso real (ADR-009): Yarn, pnpm store,
  Playwright browsers, Chrome cache, Arc cache, Xcode DerivedData.
- Semântica de reivindicação entre targets: um target específico "possui"
  seu subtree; o target amplo (`~/Library/Caches`) não mede nem limpa o que
  tem dono — elimina dupla contagem no total e deleção dupla na execução.
- Novas raízes na allowlist: `~/Library/pnpm`, `~/Library/Developer/Xcode`.
- Testes: todos os default targets passam no pathguard (invariante por
  target novo); reivindicação sem dupla contagem; broad target preserva
  subtree alheio na execução.
- Recusa por design documentada: `~/.ollama/models` (modelos são dado do
  usuário, não cache rebuildável) — fora da allowlist de propósito.
- Whitelist do usuário (`~/.config/tatu/whitelist`, um caminho por linha,
  `#` comentário): targets que conflitem são mantidos e logados como
  `kept/whitelist`. Fail-closed dentro da lib: arquivo ilegível ou com
  linha inválida faz `Plan` falhar — limpeza aborta, nunca segue sem ela.
  Comando `tatu whitelist` mostra o estado e como editar.
- Testes da whitelist: proteção de target exato, entrada aninhada protege
  o target inteiro, raiz protege nested, ilegível/inválida falham closed,
  ausente = vazia, comentários ignorados.
- Testes de integração do funil de deleção (`internal/clean/clean_test.go`)
  com `$HOME` hermético: dry-run não deleta e registra preview; limpeza real
  remove conteúdo preservando o diretório; target Trash vai para a Lixeira;
  alvo fora da allowlist é recusado e NADA executa; target inexistente é
  no-op medindo zero.

### Fixed
- `core.homeDir` agora respeita `$HOME` (antes `user.Current`, que ignora
  override de ambiente — impedia testes herméticos).
- `core.MoveToTrash` não expandia `~` (falharia em produção com paths literais).
- Resolução de symlinks cobre caminhos inexistentes ( ancestral existente
  mais próximo): sem isso, targets ainda não criados sob `/var` ficavam fora
  do prefixo `/private/var` no macOS e eram recusados indevidamente.


## [0.1.0] - 2026-11-13

### Added
- Lib `internal/core`: pathguard fail-closed (allowlist de raízes),
  roteamento para Lixeira e operations.log JSONL.
- Scanner concorrente com deadline e `scan_status` complete/partial/unavailable.
- Módulo `clean` com targets seguros nível-usuário e plano revisável.
- `status` read-only (disco via Statfs, memória via vm_stat).
- CLI `cmm`: `clean`, `scan`, `status`, `history`, `version` — todos com
  saída `--json` estável para consumo pelo app.
- Portão de confirmação: limpeza real exige `--yes` ou digitar SIM.
- App de menu bar (SwiftUI MenuBarExtra) consumindo o CLI via JSON.
- Testes: pathguard (allow/block/escape) e parser de vm_stat.
- Contrato de segurança (docs/SAFETY.md) e ADRs (docs/DECISIONS.md).

[Unreleased]: https://github.com/caduxl007/tatu/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/caduxl007/tatu/releases/tag/v0.1.0
