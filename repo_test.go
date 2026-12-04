package tatu

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The install command runs code from whoever controls the repository: the
// wrong owner = running third-party code (ADR-020). The module path is the
// source of truth; installer, README and app must point to it, and no
// leftover from another owner may remain.
func TestDistributionPointsAtModuleRepo(t *testing.T) {
	gomod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^module github\.com/([^/\s]+)/([^/\s]+)$`).FindStringSubmatch(string(gomod))
	if m == nil {
		t.Fatal("go.mod has no module github.com/<owner>/<repo>")
	}
	repo := m[1] + "/" + m[2]
	if m[1] != "caduxl007" {
		t.Fatalf("module owner = %q; the project repository is caduxl007/tatu", m[1])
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
			t.Errorf("%s does not contain %q", file, want)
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
			t.Errorf("%s still points to github.com/cadu/ (someone else)", file)
		}
	}
}
