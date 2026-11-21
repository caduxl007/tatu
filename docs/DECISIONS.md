# Decisões de Arquitetura (ADR)

Registro datado de cada decisão significativa. Nova decisão = novo número,
nunca edite uma antiga (só acrescente "Suplantada por ADR-N").

## ADR-001 — Go para lib e CLI (2026-11-13)

**Contexto:** escolha de stack para lib + CLI + menu bar app.
**Decisão:** lib e CLI em Go (stdlib-only até onde possível); app de menu bar
em SwiftUI consumindo o CLI via JSON.
**Por quê:** binário único sem dependências, cross-compilation trivial para
futuro Windows/Linux, JSON estável como único contrato com a UI (lib + CLI open source,
app nativo por cima).
**Alternativas rejeitadas:** Rust (mais rápido, mas FFI/Swift custa mais que
JSON pipe); Swift puro (acopla lib ao ecossistema Apple).

## ADR-002 — Allowlist de raízes, nunca blocklist (2026-11-13)

**Decisão:** `core.ValidateCleanPath` aceita somente caminhos dentro de
`AllowedCleanRoots` sob `$HOME`. Tudo mais é recusado.
**Por quê:** blocklists sempre atrasam uma ameaça; allowlists erram para o
lado de não fazer nada. Erro seguro > espaço liberado.

## ADR-003 — Confirmação explícita para limpeza real (2026-11-13)

**Decisão:** `cmm clean` real exige `--yes` (não-interativo) ou digitar SIM
(interativo). Dry-run é sempre livre.
**Por quê:** o pior bug possível neste domínio é deletar o que o usuário não
viu. No CLI, o equivalente ao modal de revisão é o
portão de confirmação. O app de menu bar só envia `--yes` após clique
explícito em botão de ação pós-preview.

## ADR-004 — Operations.log JSONL como fonte de verdade (2026-11-13)

**Decisão:** toda ação registra `{time, mode, action, path, bytes, reason}`
em `~/Library/Logs/clean-my-mac/operations.log`, inclusive recusas e dry-runs.
**Por quê:** auditoria pós-incidente precisa reconstruir o que aconteceu;
log falho avisa em vez de falhar silencioso.

## ADR-005 — Scan com deadline e status explícito (2026-11-13)

**Decisão:** scans têm budget total (`--budget`, default 30s) e reportam
`scan_status: complete|partial|unavailable`. Resultado parcial não alimenta
deleção automática.
**Por quê:** scan travado em mount de rede/cloud é o caso clássico de UI
congelada; e tamanho parcial lido como completo leva a estimativas falsas.

## ADR-006 — Sem dependências externas enquanto possível (2026-11-13)

**Decisão:** lib usa só stdlib (`syscall.Statfs`, `vm_stat` via exec).
**Por quê:** supply-chain: menos deps = menos vetores. Quando uma dep se
tornar necessária (ex.: gopsutil), entra por ADR própria com pin de versão.

## ADR-007 — Resolução de caminhos: ancestral existente mais próximo (2026-11-13)

**Decisão:** `resolve()` no pathguard resolve symlinks do ancestral existente
mais próximo quando o caminho final não existe, e reapensa o restante.
**Por quê:** no macOS `/var` é symlink para `/private/var`; um target legítimo
ainda não criado sob o `$HOME` real (que vive em `/var/folders/...` em testes)
ficava com prefixo não resolvido e era recusado por comparação de strings.
**Consequência:** comparação de caminhos sempre ocorre em espaço resolvido,
existente ou não. Achado pelos próprios testes do funil (fase 1) — exemplo
de por que a cobertura da camada de deleção vem antes de qualquer feature.

## ADR-008 — Whitelist do usuário: fail-closed e sobreposição total (2026-11-13)

**Decisão:** whitelist em `~/.config/cmm/whitelist`. (a) O carregamento
acontece DENTRO de `clean.Plan` — CLI, app ou qualquer consumidor que tente
limpar passa pela mesma trava; (b) arquivo existente mas ilegível ou com
linha inválida = erro e aborto da limpeza (fail-closed: nunca se roda
"sem a whitelist"); (c)
qualquer sobreposição entre entrada e target (target sob entrada, entrada
sob target) protege o target inteiro.
**Por quê:** (a) segurança que mora só no CLI é bypassável; (b) seguir sem
a whitelist transforma "proteção corrompida" em "proteção inexistente";
(c) não existe limpeza parcial de diretório na v1 — entre apagar um
subdiretório protegido por engano e manter o target inteiro, o custo
assimétrico manda manter.
**Trade-off aceito:** usuário que quer limpar `~/Library/Caches/BigApp`
exceto `keep/` não consegue na v1. Fica registrado como pendência
(limpeza com exclusões), a ser feita só com testes de deleção seletiva.

## ADR-009 — Targets por app, reivindicação de subtree e o caso Ollama (2026-11-13)

**Contexto:** fase 3 (targets por app). Mapeamento real da máquina-alvo:
Yarn 14G, Ollama 4.4G, pnpm store 4.1G, Playwright 2.1G, Arc 1.5G, Chrome 636M.

**Decisões:**
1. **Reivindicação de subtree.** Target específico possui seu caminho;
   o target amplo (`~/Library/Caches`) mede e limpa EXCLUINDO subtrees com
   dono. Sem isso: total inflado por dupla contagem e o amplo deletaria o
   que o específico acabou de limpar (ordem indefinida).
2. **Novas raízes allowlist**: `~/Library/pnpm` e `~/Library/Developer/Xcode`.
   Estreitar por target (ex.: só DerivedData) foi considerado; rejeitado
   porque a allowlist valida *superfície*, os *targets* definem o que roda.
   Archives do Xcode sob a mesma raiz nunca viram target.
3. **Ollama models recusado por design.** Modelos em `~/.ollama/models`
   são downloads intencionais do usuário (dado autoral), não cache
   rebuildável. Nem target, nem raiz allowlist. Filtro aplicado:
   "dado rebuildável, descartável ou com evidência exata?" — não.
4. **Priorização empírica.** Targets novos entram pelo tamanho medido em
   máquinas reais, não pelo palpite do mantenedor.

## ADR-010 — Uninstall: evidência exata, tudo reversível, dados por opt-in (2026-11-13)

**Decisões:**
1. **Matching exato.** Leftovers casam por igualdade de bundle ID (ex.:
   `Caches/io.cadu.faketool`, `Preferences/<id>.plist`) ou igualdade do nome
   do app (Application Support, Logs). Vizinhos com prefixo comum
   (`<id>.beta`, `<id>.helper`) NÃO casam. Regra anti-erro do domínio:
   vendor-prefix/glob em leftover já deletou dados de apps irmãos.
2. **Tudo para a Lixeira.** Uninstall não tem modo permanente v1 —
   reversibilidade máxima para a ação de maior risco.
3. **Dados pessoais por opt-in.** Prefs/Application Support ficam por padrão;
   `--with-data` remove (para a Lixeira). Preview + opt-in explícito.
4. **App rodando = recusa.** `pgrep -x --` (match literal exato): o bundle
   controla `CFBundleExecutable`, e ERE não-escapado casa qualquer coisa.
5. **Group Containers fora do escopo v1.** São compartilhados entre apps
   do mesmo TeamID; sem verificação de titularidade, não tocar.
6. **Info.plist via `plutil -convert xml1` + decoder XML sequencial.**
   A saída de `plutil -p` não é API estável (booleans mudam entre versões
   do macOS, aninhamento invisível).

## ADR-011 — Regras de idade, purge de artifacts e UX animada (2026-11-13)

**Contexto:** usuário quer configurar janelas de idade ("node_modules parado
há X dias") e feedback de terminal rico (ver onde varre, o que vai).

**Decisões:**
1. **Idade = atividade mais recente dentro do subtree** (`scan.Entry.ModTime`),
   não mtime do diretório (git/builds tocam mtimes). Testes travam isso.
2. **Predicado compartilhado.** Preview e deleção usam `childEligible`;
   no limite da deleção a idade é RE-checada (o que ativou entre preview e
   execução fica). Regra: probe e ação com o mesmo padrão.
3. **Purge é superfície separada do clean.** Artifacts de projeto vivem fora
   de AllowedCleanRoots (são locais de trabalho do usuário); a proteção
   vem de: idade default 7d, `.git` aninhado, chaves de deploy
   (id_rsa/id_ed25519/*.pem/*.key), idade não verificável = não elegível,
   `--yes` explícito. A deleção física mora em `core.PurgeRemove` —
   funil central com oplog, honrando a regra 1 do funil.
4. **`build`/`dist` só entram por causa dessas proteções** — podem conter
   arquivo autoral; sem verificação de proteção, não seriam targets.
5. **Raízes configuráveis**: `~/.config/cmm/purge_roots` substitui defaults
   (~/Projects, ~/GitHub, ~/dev, ~/src, ~/code, ~/www); ilegível = aborto.
6. **UX animada é camada, não domínio.** `internal/ui` (spinner TTY-aware,
   seções ➤, cores) só emite em TTY; pipe/JSON continua limpo e estável.
   Spinner escreve em stderr para stdout permanecer pipe-ável.

## ADR-012 — Renomear o projeto para tatu (2026-11-13)

**Contexto:** "clean-my-mac" é descritivo, mas genérico e próximo da marca
CleanMyMac. O tatu é o bicho brasileiro que cava — nome curto,
memorável e livre no Homebrew. `tatu` estava livre no Homebrew e sem CLI
homônimo relevante no GitHub.

**Decisão:** o projeto, o binário e o módulo passam a se chamar `tatu`
(`github.com/cadu/tatu`, `cmd/tatu`). Caminhos em disco:
`~/.config/tatu/whitelist`, `~/.config/tatu/purge_roots` e
`~/Library/Logs/tatu/operations.log`. Este ADR substitui os nomes `cmm`,
`~/.config/cmm/…` e `~/Library/Logs/clean-my-mac/…` citados nos ADRs
003, 004, 008 e 011; as decisões desses ADRs continuam valendo.

**Trade-off:** não há fallback nem recusa para os caminhos antigos porque
ainda não existiam usuários. Se houvesse, trocar o caminho da whitelist sem
aviso faria a proteção sumir em silêncio (regra 11) — qualquer rename
futuro de caminho de config exige recusa fail-closed quando o caminho
antigo existir.

## ADR-013 — Uninstall interativo, batch e leftovers órfãos (2026-11-13)

**Contexto:** elevar o uninstall ao nível do fluxo interativo de apps
concorrentes: seleção múltipla de apps, execução em batch e limpeza de
leftovers de apps já desinstalados.

**Decisões:**
1. **Picker interativo** (`tatu uninstall` sem flags): multi-seleção com
   busca (ui.Select, stdlib-only, raw mode via `stty`). Sem TTY → recusa
   com causa e próxima ação; batch programático usa `--bundle`/`--json`.
   Apps rodando aparecem desabilitados com motivo.
2. **Sibling guard.** Com `--with-data`, se outra cópia do mesmo bundle ID
   continua instalada, os dados pessoais FICAM (nota explícita no
   resultado). Dado compartilhado não é removido por decisão de um app só.
3. **Órfãos (`uninstall --leftovers`)**: candidatos = nomes bundle-ID
   (≥3 labels) nas raízes conhecidas que não estão instalados. Guardas
   contra falso positivo, todos fechando para NÃO deletar:
   (a) `com.apple.*` nunca; (b) helper/updater/launcher/xpc/service… não é
   bundle principal; (c) **installed-prefix guard**: candidato cujo nome
   tem um bundle instalado como prefixo em fronteira de label
   (`com.microsoft.VSCode.ShipIt` vs `com.microsoft.VSCode` instalado)
   fica — prefixo usado para RECUSAR, nunca para deletar; (d) matching
   exato de nome. Achado em smoke real: os falsos positivos acima
   existiam na primeira versão e caíram de 85 para 43 candidatos.
4. Remoção de órfão é SEMPRE via Lixeira, com `--yes`/SIM e oplog.

## ADR-014 — Layout de lib pública: pacotes importáveis com invariantes internas (2026-11-13)

**Contexto:** o projeto nasceu CLI-first com tudo em `internal/`. O objetivo
de longo prazo é ser lib embutível (app de menu bar, ferramentas de
terceiros).

**Decisões:**
1. **Pacotes top-level importáveis** (`github.com/cadu/tatu/{core,clean,
   scan,status,uninstall,purge,ui}`); o CLI é só mais um consumidor.
2. **API de lib de verdade:** `context.Context` em toda operação longa
   (parcial honesto ao cancelar); injeção sem ambiente — `Options.HomeDir`/
   `WhitelistPath` (clean), `DiscoverRoots` (purge), `ListAppsInRoots`
   (uninstall), `core.NewOpLogAt`; sentinelas para tratamento
   (`ErrWhitelistUnreadable`, `ErrRootsUnreadable`, `ErrAppNotFound`,
   `ErrProtectedPath`) com `%w`.
3. **As invariantes NÃO migram para o consumidor.** Whitelist fail-closed
   continua dentro de `clean.Plan`; funil de deleção continua em `core`.
   Embutidor ganha poder sem ganhar bypass — é o diferencial da lib e
   quebrar isso é breaking change de contrato, não refactor.
4. **Docs como API:** `doc.go` por pacote + examples executáveis
   (`example_test.go`) — o godoc é a fronteira pública; o que não está
   documentado lá não é contrato.
5. v0.x = API instável; primeiro corte estável v1.0.0 com SemVer estrito
   por tags de módulo.

## ADR-015 — Incidente: path traversal em leftovers do uninstall (2026-11-19)

**Falha:** bundle ID (`CFBundleIdentifier` do Info.plist) e nome do app
(nome do arquivo `.app`) — dados controlados por QUEM FEZ o app — viravam
nome de arquivo via `filepath.Join(home, "Library/<raiz>", <id|nome>)` sem
validação. `Join` limpa `..`: um bundle ID `../../Documents` fazia
`tatu uninstall --with-data` mandar **~/Documents inteiro para a Lixeira**;
um bundle chamado `...app` (nome `..`) apontava para `~/Library`; `.app`
(nome vazio) para `Application Support`/`Caches`/`Logs` inteiros.
Reproduzido em teste hermético antes da correção. Reversível (Lixeira),
mas o matching "exato" do ADR-010 era exato só para entradas bem-formadas.

**Camada que deveria ter pego:** o funil. `uninstall.Execute` confiava no
`Plan` recebido — ao contrário do `clean.Execute` (ADR-014), não
revalidava nada no limite da ação, e `core.MoveToTrash` não valida
caminho (o bundle vive fora de `AllowedCleanRoots`).

**Decisões:**
1. **Dado do app nunca vira caminho sem ser UM componente.** Bundle ID e
   nome precisam ser não-vazios, diferentes de `.`/`..` e sem `/` nem NUL
   (`safeComponent`). Inseguro → plano recusado com causa e próxima ação
   (remover pelo Finder) e nenhum leftover candidato. Recusar o app
   inteiro (e não só os dados) é o lado fail-closed: o bundle de um app
   com metadados hostis não merece o fluxo automático.
2. **Revalidação no limite da ação** (`validateForExecute`), antes de
   mover qualquer coisa: o bundle é filho direto de `AppsRoots` em caminho
   limpo, e cada leftover pertence ao conjunto de evidência exata do
   próprio app (`candidatePaths`, a MESMA fonte do plano). `Plan` montado à
   mão por um embutidor não escapa.
3. Regra 12 no `docs/SAFETY.md`.

**Testes que travam:** `uninstall/traversal_test.go` — bundle IDs e nomes
hostis recusados com `~/Documents` intacto; leftover e app path forjados
recusados por `Execute` sem mover nem o bundle.

**Fora deste ADR (pendente):** `Execute` ainda não re-checa se o app
passou a rodar entre o plano e a confirmação; `ExecuteOrphans` e
`core.PurgeRemove` também confiam no que recebem.

## ADR-016 — Funil do purge decide sozinho o que nunca é artifact (2026-11-19)

**Contexto:** `core.PurgeRemove` apaga PERMANENTEMENTE e, por ADR-011,
fica fora de `AllowedCleanRoots`. A única guarda própria era recusar
vazio, `/` e prefixos SIP — reproduzido em teste: `core.PurgeRemove(home)`
apagava o home inteiro, e o pai dele também. `purge.Execute` confiava no
`Artifact` recebido (público, montável à mão) e engolia erros sem oplog.
E `purge_roots` aceitava qualquer linha: com `~`, o walk (profundidade 6)
desce em `~/Library` e `~/Documents`, onde `build`/`dist`/`vendor` são
dado de app ou do usuário.

**Decisões:**
1. **O funil tem a lista de nomes.** `core.PurgeArtifactNames` é a única
   lista que `PurgeRemove` aceita; `purge.Artifacts` vira só a lista de
   descoberta. Acrescentar nome na descoberta muda o que aparece, não o
   que pode ser apagado.
2. **`PurgeRemove` exige:** caminho absoluto e canônico; nome de
   artifact; diretório REAL (symlink com nome de artifact é recusado, não
   seguido); local real (pai resolvido) fora de prefixo SIP, fora de
   `~/Library` e que não seja o home nem ancestral dele. Sem HOME → recusa.
3. **Raízes validadas (`core.ValidatePurgeRoot`)**: `/`, home, ancestral
   do home, `~/Library…`, relativa e SIP são recusadas. Uma linha ruim
   aborta o purge inteiro (`ErrUnsafeRoot`) — mesma regra fail-closed da
   whitelist (ADR-008): nada de "escaneia o resto". `~` deixa de ser raiz
   válida de propósito; o usuário lista as pastas de projetos.
4. **`Execute` revalida e registra.** Só apaga artifact estritamente sob
   as raízes ativas (`ExecuteRoots` para quem descobriu com
   `DiscoverRoots`), re-inspeciona e passa pelo funil; cada recusa vira
   linha `skipped` no oplog (regra 9), em vez de `continue` mudo.

**Testes que travam:** `core/purge_test.go` (home, pai do home,
`~/Library/…/build`, `src`, symlink `node_modules`→`~/Documents`, relativo,
`..`), `purge/purge_test.go` (raízes inseguras, artifacts forjados,
`ExecuteRoots` vs raízes do config). Smoke real: mesmos 82 artifacts
descobertos antes/depois e 0 recusas do funil nos 79 elegíveis.

**Pendente:** artifact versionado no git do projeto pai (ex.: `dist/`
commitado em GitHub Actions) ainda é elegível — `.git` só protege repo
ANINHADO.

## ADR-017 — Purge protege artifact versionado no repo pai (2026-11-19)

**Contexto:** pendente do ADR-016. A proteção `.git` do ADR-011 só olha
DENTRO do artifact (repo aninhado). `dist/` commitado (GitHub Actions em
JS publicam o bundle no repo), `vendor/` commitado (Go) ou `build/` com
script autoral versionado eram elegíveis e apagados permanentemente.
Recuperáveis com `git checkout`, mas só se o usuário perceber — e
alterações locais não commitadas nesses arquivos se perdiam.

**Decisões:**
1. Se existe repo acima do artifact (`.git` diretório ou arquivo, subindo
   até `/`), `git -C <pai> ls-files -z -- <artifact>`; qualquer arquivo
   versionado → protegido ("contains files tracked by git").
2. **Fail-closed:** git ausente, erro (ex.: `dubious ownership`) ou mais
   de 10s → protegido como "git tracking unverifiable". Sem repo acima,
   não há consulta.
3. Leitura pura: `GIT_OPTIONAL_LOCKS=0` (não reescreve o index).
4. Mora em `inspectArtifact`, então preview e a re-inspeção do `Execute`
   usam a mesma regra — versionado entre preview e ação também fica.
5. Depende do binário `git` (como `plutil`/`ps`): não é dependência Go,
   não fere o ADR-006.

**Testes que travam:** `purge/purge_test.go` — `dist` commitado protegido
e `node_modules` ignorado elegível no mesmo repo; `dist` adicionado ao
index depois do preview não é apagado. Smoke real: 79 elegíveis antes e
depois, sem custo de tempo mensurável.

## ADR-018 — App de menu bar: três superfícies, ação só com prévia fresca (2026-11-19)

**Contexto:** o app só fazia `clean`, re-medindo tudo a cada abertura
(`clean --dry-run` leva ~45 s numa máquina dev real) e confirmando com um
`confirmationDialog` sem relação de tempo com a prévia. O redesign leva
`purge` e `uninstall --leftovers` para o app.

**Decisões:**
1. **O app continua sem deletar nada**: chama o CLI, que mantém todos os
   guardas (ADR-010/011/016/017). Ações no app = `clean --yes`,
   `purge --yes --older-than X`, `uninstall --leftovers --yes`.
2. **Ação só com prévia FRESCA (< 5 min)** e confirmação inline em dois
   passos. O CLI re-descobre no momento de agir; uma prévia de meia hora
   não é o que o usuário está aprovando. Prévia velha → o botão vira
   "Atualizar prévia". Regra na store (`TatuStore.canAct`), testada com
   mutação (`StoreTests`).
3. **Confirmar arma após 0,6 s** (duplo clique não atravessa) e expira em
   10 s; mudar a prévia cancela a confirmação em aberto.
4. **Prévias em cache** (memória + `~/Library/Caches/TatuBar/previews`)
   pintam a UI na hora; vindas do disco são velhas por definição, então
   re-medem e nunca autorizam ação. Re-medição só passados 10 min.
5. **Processo do CLI com stdin NÃO-TTY e fechado**: se um comando sair sem
   `--yes`/`--dry-run`, o portão do CLI recusa em vez de esperar "SIM".
6. **Vidro só na camada de controle**, atrás de `Glass.swift` (SDK do
   macOS 26 compila o Liquid Glass; anteriores usam material). macOS 14+.

**Trade-off:** cada abertura com prévia velha grava dry-runs no oplog
(ADR-004 registra prévias). Mitigado pelo limiar de 10 min; um modo de
prévia sem log exigiria rever o ADR-004 e a regra 9.

## ADR-019 — Incidente: purge executava código de repositórios analisados (2026-11-20)

**Falha:** a proteção do ADR-017 roda `git ls-files` em todo repo que
contém um artifact. O git lê o `.git/config` do próprio repo, e
`core.fsmonitor` é um COMANDO: um projeto baixado (zip, tarball, backup
de colega) com `.git/` malicioso dentro de uma raiz de purge executava o
script do atacante em qualquer `tatu purge`, inclusive `--dry-run` — e o
app de menu bar roda essa prévia sozinho ao abrir (execução sem clique).
`GIT_OPTIONAL_LOCKS=0` não impedia. Além disso, `GIT_DIR`/`GIT_WORK_TREE`
herdados (hook, IDE) apontavam a consulta para outro repo e anulavam a
proteção. Achado em revisão de segurança; reproduzido com arquivo-marcador.

**Camada que deveria ter pego:** o próprio ADR-017 tratou o git como
oráculo confiável. Todo processo externo que lê dado controlado por
terceiros é superfície de ataque (mesma lição do `Info.plist`, ADR-015).

**Decisões:**
1. Repo analisado é NÃO confiável: `--no-optional-locks -c
   core.fsmonitor=false -c core.hooksPath=/dev/null -c
   core.untrackedCache=false` (config de linha de comando vence a do repo).
2. Ambiente limpo: remove todo `GIT_*` herdado; `GIT_CONFIG_NOSYSTEM=1`,
   `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_TERMINAL_PROMPT=0`.
3. `WaitDelay` de 1 s: neto segurando o pipe não estica o timeout.
4. Regra geral: chamar ferramenta externa sobre dado de terceiros exige
   listar e neutralizar o que ela executa por configuração do dado.

**Testes que travam:** `purge/purge_test.go` — fsmonitor configurado no
repo não roda; `GIT_DIR` herdado não esconde arquivo versionado.

## ADR-020 — Módulo e distribuição em github.com/caduxl007/tatu (2026-11-20)

**Falha:** módulo Go, `install.sh` (`REPO`), README e o comando de
instalação mostrado pelo app apontavam para `github.com/cadu/tatu`. O
repositório do projeto é `caduxl007/tatu`; `github.com/cadu` é OUTRA
pessoa e `cadu/tatu` não existe. Publicado o README, quem controla `cadu`
cria o repo e o `curl … | bash` / `go get` entregariam o código dela — com
checksum "válido", porque binário e checksum vêm da mesma origem.

**Decisões:**
1. Módulo passa a `github.com/caduxl007/tatu` (breaking para embutidores;
   v0.x, nenhum release publicado). Supersede os caminhos citados nos
   ADR-012 e ADR-014 — as decisões deles continuam valendo.
2. `go.mod` é a fonte de verdade: `repo_test.go` exige que instalador,
   README e app apontem para o mesmo dono/repo e que nenhum
   `github.com/cadu/` sobre.

**Pendente:** o repositório ainda é privado — o comando de instalação só
funciona quando ele for público (ou com `TATU_BASE_URL`).

## ADR-021 — Caminhos no APFS: proteção compara sem caixa e por identidade (2026-11-20)

**Falha:** o APFS padrão não diferencia maiúsculas (`~/library` É
`~/Library`), mas `filepath.EvalSymlinks` preserva a grafia digitada e as
guardas comparavam strings. Reproduzido em revisão de segurança:
`core.PurgeRemove("~/library/Application Support/App/build")` apagava
PERMANENTEMENTE o que a grafia canônica recusa; `ValidatePurgeRoot` aceitava
`~/LIBRARY` e o próprio home em outra caixa (o walk varreria `~/Library`);
e a whitelist `~/Library/Caches/yarn` não protegia a pasta real `Yarn`.

**Camada que deveria ter pego:** a primitiva de comparação. A allowlist do
clean já falhava no lado seguro (grafia diferente = recusa); as checagens
que PROTEGEM por "está dentro de" falhavam abertas.

**Decisões:**
1. `core.PathWithin` é a primitiva de "está dentro de" para tudo que
   protege: compara sem caixa (conservador — em volume case-sensitive no
   máximo protege a mais) e, para o que existe, por `os.SameFile` nos
   ancestrais (cobre normalização Unicode).
2. Usada no funil do purge (home, ancestrais do home, `~/Library`,
   prefixos SIP sem caixa) e na sobreposição da whitelist.
3. Regra: checagem que RECUSA/PROTEGE nunca compara caminho por string
   exata; allowlist que PERMITE pode (erra para o lado seguro).

**Testes que travam:** `core/purge_test.go` (variantes de caixa recusadas
no funil e nas raízes), `clean/whitelist_test.go` (entrada `yarn` protege
`Yarn`), `core/pathguard_test.go` (bordas do `PathWithin`).

## ADR-022 — Incidente: prévia do disco autorizava ação no app (2026-11-20)

**Falha:** o ADR-018 (item 4) prometia que prévia restaurada do disco nunca
autoriza ação, mas o restore usava a data do arquivo como frescor: reaberto
o app em < 5 min, o botão de confirmar ficava ativo. A prévia de Projetos
salva também não guardava a idade (`--older-than`): com 90 dias na tela e
o app reaberto em 7 dias, a ação rodava `purge --yes --older-than 7d` —
apagando MAIS do que foi mostrado. Trocar a idade rápido tinha o mesmo
efeito em memória (o resultado que chegasse por último vencia), e cache com
data no futuro ficava "fresco" para sempre. Achado em revisão de segurança;
o teste existente só cobria uma reabertura uma hora depois.

**Decisões (complementam o ADR-018):**
1. `Loadable.updatedAt` é só exibição; `actionableAt` só existe para prévia
   medida NESTA execução — é o único campo que autoriza ação.
2. Toda prévia guarda os argumentos que a produziram; `canAct` exige que
   batam com os atuais, e um resultado de argumentos superados é descartado
   sem tocar no estado.
3. Cache em disco indexado por (seção, argumentos).
4. Idade negativa (relógio voltou / cache de backup) = velha.
5. Recusa no `perform` vira mensagem ("atualize a prévia"), nunca silêncio.

**Testes que travam:** `PreviewAuthorizationTests` — reabertura em 1 min
não autoriza; prévia de outra idade não aparece; resultados fora de ordem
mantêm só a idade atual; cache datado no futuro é velho; recusa explica.

## ADR-023 — Órfãos: inventário completo e nada de Preferences (2026-11-20)

**Falha:** `uninstall --leftovers` montava a lista de apps instalados só com
`Contents/Info.plist` de filhos DIRETOS das raízes, comparava bundle ID com
caixa e varria Preferences. Em revisão de segurança (com probe) marcou como
órfão — e ofereceu mandar para a Lixeira — dados de apps INSTALADOS: app do
Setapp (`/Applications/Setapp/…`), app de iOS no Mac (sem `Contents/`),
`dev.zed.zed` com o Zed instalado como `dev.zed.Zed`, domínios que não são
apps (`com.microsoft.office`, `org.cups.PrintingPrefs`). Na máquina real,
`com.raycast.shared` aparecia com o Raycast instalado. `Containers/<id>` é
o dado inteiro de um app sandboxed.

**Decisões:**
1. Inventário = varredura recursiva das raízes (3 níveis, sem entrar em
   `.app`) + apps de iOS (`Wrapper/*.app/Info.plist`) + Spotlight
   (`mdfind` de bundles de app + um único `mdls`). Spotlight soma, nunca é
   a única fonte; injetável (`SpotlightBundleIDs`) para testes herméticos.
2. Bundle ID comparado sem caixa.
3. Preferences fora da busca de órfãos: KB de ganho, maior risco.
4. Fabricante com app instalado (dois primeiros labels) protege o
   candidato — prefixo usado só para RECUSAR (direção segura do ADR-010).

**Resultado real:** 45 → 12 candidatos, mesmos 1,7 GB recuperáveis.

**Risco residual:** caches de ferramentas de linha de comando
(`org.swift.swiftpm`) e diretórios com nome de SDK
(`com.bugsnag.Bugsnag`) ainda aparecem: não há app cujo inventário os
reivindique. São pequenos e vão para a Lixeira (reversível).

**Testes que travam:** `uninstall/orphans_test.go`.

## ADR-024 — Cadeia de release: script testado, SHA pinning, attestation, Go suportado (2026-11-20)

**Contexto (revisão de segurança):** (1) o CI gravava `dist/tatu-…` no
`checksums.txt` e o `install.sh` procura o nome puro — nenhuma instalação
via `curl | bash` funcionava (falhava fechado e empurrava para o download
manual sem verificação); (2) o job de release, com `contents: write`, rodava
`softprops/action-gh-release@v2` e outras ações por TAG (mutável); (3) o
checksum vinha da mesma origem do binário — integridade, não autoria;
(4) Go 1.24 fora de suporte, com 2 CVEs alcançáveis no binário
(`encoding/xml` sem limite de recursão, lendo `Info.plist` de terceiros);
(5) o instalador não forçava HTTPS, não validava a versão e rodava pela
metade se o download fosse interrompido.

**Decisões:**
1. `scripts/release.sh` é a única fonte de binários + checksums (CI e
   testes); `scripts/test-install.sh` roda o `install.sh` de ponta a ponta
   contra uma release local (`file://`) no CI: íntegra instala; adulterada,
   sem checksum, `http://`, versão malformada e script truncado recusam.
2. Builds `CGO_ENABLED=0 -trimpath -buildvcs=false`, iguais nas duas
   arquiteturas.
3. Ações fixadas por SHA; `gh release create` no lugar da ação de
   terceiros; `persist-credentials: false`; sem cache no job de release.
4. Attestation de proveniência (`actions/attest-build-provenance`);
   verificação documentada (`gh attestation verify`). O instalador ainda
   não exige — depende de `gh` autenticado na máquina do usuário.
5. `go 1.25.0` mínimo + `toolchain go1.26.11`; `govulncheck` no código
   (check) e nos binários (release). Versão de `govulncheck` fixada.
6. Instalador: corpo em `main()`, curl `--proto =https --tlsv1.2` (também em
   redirect; `file://` só para espelho local explícito), versão `vX.Y.Z`.

**Pendente:** assinatura Developer ID + notarização (binário e app).

## ADR-025 — Purge: área permitida é allowlist (2026-11-20)

**Contexto (revisão de segurança):** `ValidatePurgeRoot` e o funil só
recusavam SIP, `~/Library` e o home/ancestrais — uma blocklist. Aceitavam
`/Applications` (node_modules dentro de apps Electron: idle, fora de git,
elegíveis — apagar quebra o app), `/opt/homebrew` e `/usr/local` (pacotes
globais), `/Users/Shared` e `~/Documents` inteiro (onde "build"/"dist" é
dado autoral). Supersede o item 2 do ADR-016 nesse ponto.

**Decisões:**
1. Funil e raízes só aceitam caminho estritamente dentro do home, ou numa
   subpasta de volume externo (`/Volumes/<volume>/<pasta>`; a raiz do
   volume não).
2. Nada dentro de um bundle `.app` (qualquer componente), em qualquer lugar.
3. Raiz não pode ser uma pasta-padrão inteira (Documents, Desktop,
   Downloads, Pictures, Movies, Music, Public, Applications); subpasta
   explícita (`~/Documents/code`) vale.

**Testes que travam:** `core/purge_test.go` (`TestPurgeRootsAreAnAllowlist`,
`TestPurgeRemoveRefusesOutsideAllowedAreas`). Smoke real inalterado (79).

## ADR-026 — Purge exige contexto de projeto e protege trabalho não commitado (2026-11-20)

**Contexto (revisão de segurança, com probe):** (1) `build`, `dist`,
`target`, `vendor`, `.build` são nomes genéricos: um pacote Go
`internal/build` fora do git e parado era elegível para exclusão
permanente; (2) o `ls-files` do ADR-017 só protegia arquivo VERSIONADO —
arquivo novo, nem versionado nem ignorado, dentro de `build/` (trabalho
não commitado) era apagado.

**Decisões:**
1. Nome genérico só é artifact com o arquivo de projeto da ferramenta ao
   lado (`package.json`, `Cargo.toml`, `go.mod`, `Package.swift`, `pom.xml`
   etc. — tabela `projectMarkers`). `node_modules`/`.next`/`.turbo` são
   específicos e não precisam.
2. Dentro de um repo, uma única consulta `git ls-files -t --cached
   --others --exclude-standard` (com o endurecimento do ADR-019): `H` =
   versionado → fica; `?` = novo e não ignorado → fica. Só o que o projeto
   IGNORA (saída de build declarada) é elegível.

**Efeito real:** 79 → 78 elegíveis; o protegido é um `dist/` que o repo não
ignora — o tatu não distingue build de trabalho; adicionar ao `.gitignore`
resolve.

**Testes que travam:** `purge/purge_test.go`
(`TestGenericArtifactNeedsProjectMarker`,
`TestUntrackedUnignoredFilesInRepoAreProtected`).

## ADR-027 — Incidente: o clean apagava o próprio operations.log; oplog verdadeiro (2026-11-20)

**Falha:** o alvo padrão `user-logs` limpa os filhos de `~/Library/Logs` —
e o operations.log mora em `~/Library/Logs/tatu/`. Toda limpeza real
apagava o histórico de auditoria inteiro, e as escritas seguintes falhavam
em silêncio porque `Append` engolia o erro. Ficou invisível porque nenhum
teste conferia o log DEPOIS de uma limpeza real e porque falha de log não
aparecia em lugar nenhum. Foi revelado pelo próprio aviso de falha de
oplog introduzido aqui (o teste de `--yes` passou a falhar).

Na mesma revisão: um filho recusado no meio de um alvo do clean abortava o
resto e registrava 0 bytes mesmo após apagar parte; no purge, exclusão
interrompida no meio era registrada como "mantido".

**Camada que deveria ter pego:** a regra 9 ("falha de log avisa, não
silencia") não tinha mecanismo — `Append` retornava erro que ninguém lia.

**Decisões:**
1. `core.OpLogDir` é reivindicado pelo próprio tatu: alvos acima dele não
   o medem nem limpam, e o funil (`RemoveCleanPathIn`/`TrashCleanPathIn`)
   recusa o diretório e qualquer ancestral dele.
2. `OpLog.Err()` guarda a primeira falha de escrita; clean, purge,
   uninstall e `--leftovers` terminam com erro (código ≠ 0) se o histórico
   ficou incompleto. Log em 0600, diretório em 0700.
3. Clean: filho recusado é registrado e o laço segue; o registro do alvo
   traz os bytes realmente apagados.
4. Purge: remoção que para no meio grava `action: "partial"` e devolve
   `core.ErrPartialRemoval` — nunca "mantido".

**Testes que travam:** `clean/clean_test.go`
(`TestCleanNeverDeletesItsOwnOperationsLog`,
`TestRefusedChildDoesNotHideWhatWasDeleted`), `core/pathguard_test.go`
(`TestFunnelRefusesOwnOplogDir`), `core/purge_test.go` (parcial, falha de
escrita), `cmd/tatu/gate_test.go` (`TestOplogFailureIsReported`).

## ADR-028 — App: binário escolhido por ordem fixa e confiança, não por data (2026-11-20)

**Contexto (revisão de segurança):** o app executa o `tatu` com `--yes`.
A regra "o mais recente entre ~/.local/bin, /opt/homebrew/bin e
/usr/local/bin vence" (introduzida para um binário velho em /usr/local/bin
não sombrear reinstalações) deixava um `tatu` plantado com data forjada
num diretório gravável por outros administradores (`/opt/homebrew/bin` é
`drwxrwxr-x admin`) vencer o instalado. `TATU_BIN` valia em release
(`launchctl setenv` por qualquer processo do usuário).

**Decisões:**
1. Ordem fixa: `~/.local/bin` (instaladores) → `/opt/homebrew/bin` →
   `/usr/local/bin`. Data não decide nada.
2. Só vale executável cujo arquivo e pastas (a do link e a do destino
   resolvido) pertençam ao usuário ou ao root e não sejam graváveis por
   grupo/outros (`Tatu.isTrustedExecutable`). Nenhum candidato confiável =
   app mostra "não instalado".
3. `TATU_BIN` só em build de debug e só caminho absoluto.

**Pendente:** com releases assinadas (Developer ID), verificar a
assinatura do binário contra o time.

## Pendentes (decidir antes de publicar/evoluir)

- Idade do purge/clean usa só mtime: npm e extratores preservam mtime antigo
  (artifact instalado ontem parece velho). `max(mtime, ctime)` seria mais
  conservador, mas ctime não é ajustável em teste — precisa de outra
  estratégia de teste antes.
- Assinatura Developer ID + notarização (CLI e app); com ela, o app pode
  verificar a assinatura do binário (ADR-028) e o instalador exigir a
  attestation (ADR-024).
- Oplog: um registro por target (não por arquivo), sem rotação e lido
  inteiro por `history`; definir rotação e `history --limit`.
- Órfãos: caches de ferramentas de linha de comando e pastas com nome de
  SDK ainda aparecem (ADR-023).

- Limpeza com exclusões (whitelist dentro do target) — só com testes de
  deleção seletiva (ver ADR-008).
- Helper privilegiado (SMAppService) para caches de sistema.
