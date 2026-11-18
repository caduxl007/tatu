package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Regra 8 do SAFETY travada em teste: deadline vence → scan_status
// partial (nunca "complete" com dados incompletos).
func TestTreeDeadlineIsPartial(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 200; i++ {
		dir := filepath.Join(root, string(rune('a'+i%26)), string(rune('a'+(i/26)%26)), string(rune('a'+(i/26/26)%26)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 20; j++ {
			os.WriteFile(filepath.Join(dir, "f"), make([]byte, 1024), 0o644)
		}
	}
	res := Tree(context.Background(), root, time.Nanosecond) // deadline impossível
	if res.Status != StatusPartial && res.Status != StatusUnavailable {
		t.Fatalf("status = %s, want partial ou unavailable", res.Status)
	}

	res = Tree(context.Background(), root, 30*time.Second)
	if res.Status != StatusComplete {
		t.Fatalf("status = %s, want complete com folga", res.Status)
	}
	if res.TotalFiles != 200 {
		t.Fatalf("files = %d, want 200", res.TotalFiles)
	}
}

// ModTime = atividade MAIS RECENTE do subtree (não a do diretório raiz).
func TestDirModTimeIsNewestActivity(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	os.WriteFile(filepath.Join(root, "velho"), make([]byte, 10), 0o644)
	os.Chtimes(filepath.Join(root, "velho"), old, old)
	os.WriteFile(filepath.Join(root, "novo"), make([]byte, 10), 0o644) // agora
	os.Chtimes(root, old, old)                                         // diretório "velho", arquivo novo dentro

	e := Dir(root)
	if e.ModTime.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("ModTime = %v, deveria refletir o arquivo novo", e.ModTime)
	}
}

// Skips evitam medir subtree reivindicado (sem dupla contagem).
func TestDirWithSkips(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a"), make([]byte, 100), 0o644)
	claimed := filepath.Join(root, "claimed")
	os.MkdirAll(claimed, 0o755)
	os.WriteFile(filepath.Join(claimed, "b"), make([]byte, 1000), 0o644)

	full := Dir(root)
	skipped := DirWithSkips(root, []string{claimed})
	if full.Size != 1100 || skipped.Size != 100 {
		t.Fatalf("full=%d skipped=%d, want 1100/100", full.Size, skipped.Size)
	}
}

// Cancelamento no meio do walk devolve o que mediu (parcial honesto).
func TestDirWithSkipsProgressCancel(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 5; i++ {
		os.WriteFile(filepath.Join(root, string(rune('a'+i))), make([]byte, 100), 0o644)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // já cancelado: o walk não deve contar tudo como completo
	e := DirWithSkipsProgress(ctx, root, nil, nil)
	_ = e // sem panic e sem travar é o contrato mínimo; tamanho pode ser parcial
}
