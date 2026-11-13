package core

import "os"

// PurgeRemove apaga permanentemente um artifact rebuildável de projeto
// (node_modules, target…). Fora das AllowedCleanRoots POR DESIGN (ADR-011):
// purge é uma superfície separada, guardada por idade, proteções (.git
// aninhado, chaves de deploy) e --yes explícito — não por allowlist de
// caches. Como toda deleção, passa por core e deixa oplog.
func PurgeRemove(path string, size int64, log *OpLog) error {
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	if log != nil {
		log.Append(OpRecord{
			Mode:   ModePermanent,
			Action: "removed",
			Path:   path,
			Bytes:  size,
			Reason: "purge:artifact",
		})
	}
	return nil
}
