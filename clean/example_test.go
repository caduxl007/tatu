package clean_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/caduxl007/tatu/clean"
)

// Exemplo canônico: montar um plano, revisar e executar em dry-run.
// Roda de verdade (examples são testes): usa um HOME temporário.
func Example() {
	home, _ := os.MkdirTemp("", "tatu-example")
	defer os.RemoveAll(home)
	oldHome, _ := os.UserHomeDir()
	os.Setenv("HOME", home)
	defer os.Setenv("HOME", oldHome)

	// cache fake para o plano ter o que medir
	os.MkdirAll(filepath.Join(home, "Library/Caches/Demo"), 0o755)
	os.WriteFile(filepath.Join(home, "Library/Caches/Demo/blob"), make([]byte, 2048), 0o644)

	plan, err := clean.Plan(clean.DefaultTargets())
	if err != nil {
		fmt.Println("erro:", err) // whitelist ilegível = fail-closed
		return
	}
	var total int64
	for _, it := range plan {
		if it.Error != "" || it.Whitelisted {
			continue // recusas e whitelisted são dados, não erros
		}
		total += it.Size
	}
	fmt.Println("plano montado; bytes elegíveis > 0:", total > 0)
	// Output: plano montado; bytes elegíveis > 0: true
}

// ExamplePlanWithOpts demonstra idade e injeção: só o que está idle
// há mais de 30 dias entra no plano.
func ExamplePlanWithOpts() {
	home, _ := os.MkdirTemp("", "tatu-age")
	defer os.RemoveAll(home)

	cache := filepath.Join(home, "Library/Caches/Stale")
	os.MkdirAll(cache, 0o755)
	stale := filepath.Join(cache, "old.bin")
	os.WriteFile(stale, make([]byte, 100), 0o644)
	past := time.Now().Add(-40 * 24 * time.Hour)
	os.Chtimes(stale, past, past)
	os.Chtimes(cache, past, past) // criar o diretório é atividade: envelhece também

	opts := clean.Options{HomeDir: home, OlderThan: 30 * 24 * time.Hour}
	plan, err := clean.PlanWithOpts(context.Background(), clean.DefaultTargets(), opts)
	if err != nil {
		fmt.Println("erro:", err)
		return
	}
	for _, it := range plan {
		if it.Target.ID == "user-cache" {
			fmt.Println("user-cache elegível:", it.Size == 100)
		}
	}
	// Output: user-cache elegível: true
}
