package core

import "testing"

func TestValidateCleanPathAllowsUserCaches(t *testing.T) {
	if err := ValidateCleanPath("~/Library/Caches/com.apple.Safari"); err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
}

func TestValidateCleanPathRejectsSystem(t *testing.T) {
	for _, p := range []string{
		"/System/Library",
		"/Library/Apple/usr/share",
		"/private/var/db/powerlog/foo",
		"/etc",
		"/Users",
		"~/Documents",
	} {
		if err := ValidateCleanPath(p); err == nil {
			t.Fatalf("expected refusal for %q", p)
		}
	}
}

func TestValidateCleanPathRejectsEscape(t *testing.T) {
	// symlink apontando para fora das raízes permitidas
	if err := ValidateCleanPath("~/Library/Caches/../../../System"); err == nil {
		t.Fatal("expected refusal for traversal escape")
	}
}
