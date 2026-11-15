// Package status coleta métricas de saúde do sistema (read-only):
// disco via Statfs, memória via vm_stat. Collect degrada (collect_errors)
// em vez de falhar; Watch emite snapshots NDJSON periódicos, com hostname
// cacheado e intervalo clampado.
package status
