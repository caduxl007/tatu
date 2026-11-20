package tatu

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// O comando de instalação roda código de quem controla o repositório: dono
// errado = execução de código de terceiros (ADR-020). O caminho do módulo é
// a fonte de verdade; instalador, README e app têm que apontar para ele, e
// nenhum resquício de outro dono pode sobrar.
func TestDistributionPointsAtModuleRepo(t *testing.T) {
	gomod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^module github\.com/([^/\s]+)/([^/\s]+)$`).FindStringSubmatch(string(gomod))
	if m == nil {
		t.Fatal("go.mod sem module github.com/<dono>/<repo>")
	}
	repo := m[1] + "/" + m[2]
	if m[1] != "caduxl007" {
		t.Fatalf("dono do módulo = %q; o repositório do projeto é caduxl007/tatu", m[1])
	}

	must := map[string]string{
		"install.sh": `REPO="` + repo + `"`,
		"README.md":  "raw.githubusercontent.com/" + repo + "/",
		"app/TatuBar/Sources/TatuBar/TatuService.swift": "raw.githubusercontent.com/" + repo + "/",
	}
	for file, want := range must {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s não contém %q", file, want)
		}
	}

	stale := regexp.MustCompile(`github(usercontent)?\.com/cadu/`)
	for _, file := range []string{"install.sh", "README.md", "doc.go", "SECURITY.md",
		"app/TatuBar/Sources/TatuBar/TatuService.swift"} {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if loc := stale.FindIndex(data); loc != nil {
			t.Errorf("%s ainda aponta para github.com/cadu/ (outra pessoa)", file)
		}
	}
}
