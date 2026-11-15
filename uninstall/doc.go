// Package uninstall remove apps com seus leftovers, com evidência exata
// de bundle (ADR-010): matching exato por bundle ID ou nome do app,
// nunca vendor-prefix ou wildcard; tudo para a Lixeira; app em execução
// é recusado; Group Containers ficam de fora; dados pessoais só com
// WithData. FindOrphans cobre apps já desinstalados, com guardas
// anti-falso-positivo (ADR-013).
package uninstall
