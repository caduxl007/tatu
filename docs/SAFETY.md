# Contrato de Segurança

Este documento é o contrato que todo código deste repo deve respeitar.
Ele condensa lições de incidentes documentados de cleaners anteriores.
Mudanças aqui exigem PR.

## As 13 regras

1. **Preview antes de tudo.** Nenhuma limpeza real executa sem que o usuário
   tenha como ver exatamente o que será afetado. O CLI exige `--yes` ou
   confirmação digitada para modo real. Sem exceções.

2. **Fail-closed.** Se a lib não consegue provar que um caminho é seguro,
   ela recusa — nunca "tenta do mesmo jeito". Recusa nomeia a causa e a
   próxima ação (`refused: <motivo>` no plan).

3. **Funil único de deleção.** Toda deleção passa pelo package `core`
   (validação + oplog). Código novo não pode chamar `os.Remove*` direto em
   caminho de usuário — review rejeita. O funil decide sozinho: cada
   função de deleção do `core` recusa o que nunca é alvo dela, mesmo que o
   chamador (CLI, app, lib) peça (ADR-014/016).

4. **Allowlist, não blocklist.** Só se limpa dentro de raízes conhecidas
   (`core.AllowedCleanRoots`). Blocklists sempre deixam um furo; allowlists
   deixam um item fora, que é o erro seguro.

5. **SIP/TCC intocáveis.** `/System`, `/Library/Apple`, `/private/var/db/powerlog`,
   `/Library/Updates`, `/macOS Install Data` nunca são alvo — nem com sudo,
   nem com permissão do usuário.

6. **Bancos SQLite vivos nunca.** `Current*` DBs de telemetria
   têm WAL/SHM que um writer pode estar usando; mtime/tamanho não provam
   inatividade. Só arquivos `Archived*`/rotacionados são elegíveis.

7. **Cache rebuildável = permanente; resto = Trash.** Deleção permanente só
   para artefatos que o sistema/app reconstrói. Qualquer dúvida → Lixeira.

8. **Scan parcial nunca deleta.** Resultado com `scan_status: partial` não
   alimenta deleção automática; a UI mostra o que faltou.

9. **Auditoria completa.** Toda ação (inclusive recusas e dry-runs) gera uma
   linha em `~/Library/Logs/tatu/operations.log`. Falha de log avisa,
   não silencia (`OpLog.Err`, código de saída ≠ 0). O próprio log é
   intocável: nenhum alvo ou funil apaga o diretório dele (ADR-027).

10. **Sudo é evento, não estado.** Cada operação privilegiada é pedida,
    justificada e registrada individualmente. Consentimento de ontem não
    vale hoje (consentimento não persiste entre comandos).

11. **Whitelist do usuário é sagrada e fail-closed.** `~/.config/tatu/whitelist`
    protege caminhos escolhidos pelo usuário; sobreposição com um target
    protege o target inteiro. Se o arquivo existe mas não pode ser lido ou
    está malformado, a limpeza **para** — o carregamento vive dentro de
    `clean.Plan`, então nenhum consumidor (CLI, app) burla: nunca se roda
    "sem a whitelist".

12. **Dado externo nunca vira caminho sem validação de componente.**
    Bundle ID, nome de app, nome vindo de Info.plist ou de qualquer arquivo
    que um terceiro controla só entra num caminho como UM componente
    (não vazio, sem `/`, sem `.`/`..`). E o limite da ação revalida o
    caminho final — o plano pode ter sido montado à mão (ADR-015).

13. **Proteção não compara caminho por string exata.** O APFS não
    diferencia maiúsculas: toda checagem que protege ("está dentro de
    ~/Library", "sobrepõe a whitelist") usa `core.PathWithin` (sem caixa +
    identidade de arquivo). Só a allowlist que PERMITE compara exato,
    porque ali errar é recusar (ADR-021).

## Camadas de defesa

| Camada | Mecanismo | Onde |
|---|---|---|
| 1. Dados | Targets pré-aprovados, data-only | `clean.DefaultTargets()` |
| 2. Validação | Allowlist de raízes + symlinks resolvidos | `core.ValidateCleanPath` |
| 3. Execução | Funil único com Trash/oplog/dry-run | `clean.Execute` → `core` |
| 4. UX | `--dry-run` default mental, `--yes` obrigatório | `cmd/tatu` |
| 5. Testes | Pathguard + refusal travados em teste | `core/*_test.go` |

## Reportar vulnerabilidade

Ver SECURITY.md. Deleção indecente de dados = severidade máxima.
