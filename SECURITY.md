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

## Superfície e defesas

Ver [docs/SAFETY.md](docs/SAFETY.md) — allowlist de raízes, funil único de
deleção, porta de confirmação, operations.log completo.

## Escopo do suporte

Apenas a versão mais recente (`releases/latest`).
