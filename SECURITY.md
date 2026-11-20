# Política de Segurança

## Reportar

Reporte vulnerabilidades pelo canal privado do GitHub
(**Security → Report a vulnerability**). Não abra issue pública para
vulnerabilidades. Resposta em até 72h.

## Modelo de ameaça

Este software deleta arquivos. As classes de risco, em ordem de severidade:

1. **Deleção de dados do usuário** (documentos, credenciais, sessões) — máxima
2. **Escapes do sandbox de paths** (symlink/traversal para fora das raízes permitidas)
3. **Deleção de estado vivo** (DBs SQLite em uso, locks de transação)
4. **Execução privilegiada indevida** (sudo sem consentimento específico)
5. **Vazamento via log** (paths sensíveis em logs compartilhados)
6. **Cadeia de distribuição** — quem controla o repositório, a release ou
   uma ação do CI controla o código que o usuário executa: `install.sh`
   (repo correto — ADR-020; só HTTPS; checksum fail-closed; corpo em
   `main()`), release (ações fixadas por SHA, `govulncheck` nos binários,
   attestation de proveniência — ADR-024) e o binário que o app de menu
   bar executa.
7. **Execução via dado de terceiros** — ferramentas externas sobre dados
   não confiáveis (`git` em repos analisados — ADR-019; `plutil` em
   `Info.plist` — ADR-015).

## Superfície e defesas

Ver [docs/SAFETY.md](docs/SAFETY.md) — allowlist de raízes, funil único de
deleção, porta de confirmação, operations.log completo.

## Escopo do suporte

Apenas a versão mais recente (`releases/latest`).
