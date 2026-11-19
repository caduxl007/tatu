package core

import (
	"os"
	"path/filepath"
	"testing"
)

// Leftovers de um app costumam ter o MESMO basename (Caches/<id>,
// WebKit/<id>, Containers/<id>…) e são movidos no mesmo milissegundo.
// Cada um precisa de um destino próprio na Lixeira: nem erro no meio do
// lote, nem sobrescrita silenciosa de um item já na Lixeira.
func TestMoveToTrashSameBasenameDirs(t *testing.T) {
	home := t.TempDir()
	const id = "io.cadu.coll"
	var srcs []string
	for _, d := range []string{"Application Support", "Caches", "WebKit", "Containers", "Logs"} {
		dir := filepath.Join(home, "Library", d, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "origem"), []byte(d), 0o644); err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, dir)
	}
	seen := map[string]bool{}
	for _, src := range srcs {
		dst, err := MoveToTrashIn(home, src)
		if err != nil {
			t.Fatalf("MoveToTrashIn(%s): %v", src, err)
		}
		if seen[dst] {
			t.Fatalf("destino repetido na Lixeira: %s", dst)
		}
		seen[dst] = true
	}
	assertTrashHolds(t, home, len(srcs))
}

func TestMoveToTrashSameBasenameFilesNeverOverwrite(t *testing.T) {
	home := t.TempDir()
	const name = "io.cadu.coll.plist"
	var srcs []string
	for _, d := range []string{"Preferences", "Preferences/ByHost", "Caches", "Logs"} {
		p := filepath.Join(home, "Library", d, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o644); err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, p)
	}
	for _, src := range srcs {
		if _, err := MoveToTrashIn(home, src); err != nil {
			t.Fatalf("MoveToTrashIn(%s): %v", src, err)
		}
	}
	assertTrashHolds(t, home, len(srcs))
}

// assertTrashHolds verifica que a Lixeira tem exatamente want itens e
// que nenhum conteúdo foi perdido (cada origem distinta sobreviveu).
func assertTrashHolds(t *testing.T, home string, want int) {
	t.Helper()
	trash := filepath.Join(home, ".Trash")
	entries, err := os.ReadDir(trash)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != want {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("Lixeira tem %d itens, want %d: %v", len(entries), want, names)
	}
	contents := map[string]bool{}
	for _, e := range entries {
		p := filepath.Join(trash, e.Name())
		if e.IsDir() {
			p = filepath.Join(p, "origem")
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("item na Lixeira ilegível %s: %v", e.Name(), err)
		}
		contents[string(data)] = true
	}
	if len(contents) != want {
		t.Fatalf("conteúdo perdido/sobrescrito: %d origens distintas, want %d", len(contents), want)
	}
}

func TestMoveToTrashMissingSourceLeavesNoPlaceholder(t *testing.T) {
	home := t.TempDir()
	if _, err := MoveToTrashIn(home, filepath.Join(home, "nao-existe")); err == nil {
		t.Fatal("esperava erro para origem inexistente")
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".Trash"))
	if len(entries) != 0 {
		t.Fatalf("Lixeira deveria estar vazia, tem %d itens", len(entries))
	}
}
