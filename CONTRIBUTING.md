# Contribuindo

## Regra de ouro

Este projeto deleta arquivos nas máquinas dos usuários. Na dúvida, erra para
o lado de NÃO deletar. Leia [docs/SAFETY.md](docs/SAFETY.md) antes do
primeiro PR — ele é contrato, não sugestão.

## Checklist de PR

- [ ] `make vet test fmt` passando localmente
- [ ] Mudança em caminho de deleção? Leia docs/SAFETY.md item por item e
      diga no PR quais camadas você tocou
- [ ] Novo target de limpeza? Precisa: ser rebuildável OU ir para a Lixeira,
      passar por `core.ValidateCleanPath`, e ter teste de recusa
- [ ] Mudança de comportamento visível? Atualiza CHANGELOG.md
- [ ] Decisão estrutural? Novo ADR em docs/DECISIONS.md

## Fluxo

1. Fork → branch `feat/...` ou `fix/...`
2. Commits no padrão Conventional Commits (`feat:`, `fix:`, `docs:`, `sec:`)
3. PR descrevendo o *porquê*; o *o quê* está no diff
4. Versionamento SemVer via tags `vX.Y.Z`; CHANGELOG mantido à mão

## O que nunca será aceito

- `os.RemoveAll` fora do funil `core`
- Target com glob de vendor (`~/Library/Caches/Adobe*` casa apps irmãos por engano)
- "Só mais uma flag" para casos-borda: default melhor > knob
- Deleção de DB SQLite vivo, staging de Software Update, qualquer coisa sob `/System`
