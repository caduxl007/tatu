// Package purge encontra artifacts rebuildáveis de projetos
// (node_modules, target, dist…) com regra de idade e proteções.
//
// Proteções (ADR-011): artifact com .git aninhado, chave de deploy ou
// idade não verificável NUNCA é elegível. Idade = atividade mais recente
// dentro do artifact. Raízes configuráveis em ~/.config/tatu/purge_roots
// (ilegível = aborto, fail-closed) ou injetadas via DiscoverRoots.
// A deleção física é core.PurgeRemove (funil + oplog).
package purge
