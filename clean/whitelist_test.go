package clean

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/caduxl007/tatu/core"
)

func writeWhitelist(t *testing.T, content string) {
	t.Helper()
	p := WhitelistPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(p) })
}

// Whitelist protecting the exact target: plan flags it, execution is a no-op,
// file intact and the oplog records kept/whitelist.
func TestWhitelistProtectsExactTarget(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/Precious", 4096)
	writeWhitelist(t, "~/Library/Caches/Precious\n")

	log, _ := core.NewOpLog()
	plan, err := Plan([]Target{{ID: "precious", Kind: KindUserCache, Label: "Precious", Path: "~/Library/Caches/Precious"}})
	if err != nil {
		t.Fatal(err)
	}
	if !plan[0].Whitelisted {
		t.Fatal("expected item to be whitelisted")
	}

	total, freed := Execute(plan, false, log)
	if total != 0 || freed["precious"] != 0 {
		t.Fatalf("whitelisted target executed: total=%d", total)
	}
	mustExist(t, filepath.Join(cache, "payload.bin"))

	recs, _ := log.Read()
	if len(recs) == 0 || recs[0].Reason != "whitelist" || recs[0].Action != "kept" {
		t.Fatalf("expected kept/whitelist record, got %+v", recs)
	}
}

// A whitelist entry INSIDE the target (subdirectory) also protects the whole
// target: there is no partial cleanup in v1 — err on the side of not deleting.
func TestWhitelistInsideTargetProtectsWhole(t *testing.T) {
	home := newHome(t)
	seedCache(t, home, "Library/Caches/BigApp/keep", 4096)
	writeWhitelist(t, "~/Library/Caches/BigApp/keep\n")

	plan, err := Plan([]Target{{ID: "bigapp", Kind: KindUserCache, Label: "BigApp", Path: "~/Library/Caches/BigApp"}})
	if err != nil {
		t.Fatal(err)
	}
	if !plan[0].Whitelisted {
		t.Fatal("expected overlap with nested whitelist entry to protect target")
	}
}

// A whitelist entry broader than the target (root) protects everything under it.
func TestWhitelistRootProtectsNested(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "~/Library/Caches\n")

	plan, err := Plan(DefaultTargets())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range plan {
		if it.Target.Path == "~/Library/Caches" && !it.Whitelisted {
			t.Fatal("expected ~/Library/Caches whitelisted")
		}
	}
}

// Fail-closed: existing but unreadable whitelist = Plan returns an error.
func TestUnreadableWhitelistFailsClosed(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "~/Library/Caches/X\n")
	if err := os.Chmod(WhitelistPath(), 0o000); err != nil {
		t.Skip("cannot chmod (running as root?)")
	}
	t.Cleanup(func() { os.Chmod(WhitelistPath(), 0o644) })

	if _, err := Plan(DefaultTargets()); err == nil {
		t.Fatal("expected Plan to fail-closed on unreadable whitelist")
	}
}

// An invalid line in the file is also fail-closed.
func TestMalformedWhitelistFailsClosed(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "invalid-relative-path\n")
	if _, err := Plan(DefaultTargets()); err == nil {
		t.Fatal("expected Plan to fail-closed on malformed whitelist")
	}
}

// Missing file = empty list, no error (default behavior).
func TestMissingWhitelistIsEmpty(t *testing.T) {
	newHome(t)
	wl, err := LoadWhitelist()
	if err != nil || len(wl.Entries) != 0 {
		t.Fatalf("expected empty whitelist, got %v (%v)", wl, err)
	}
}

// Comments and blank lines are ignored.
func TestWhitelistComments(t *testing.T) {
	newHome(t)
	writeWhitelist(t, "# protected on request\n\n~/Library/Caches/Precious\n# fim\n")
	wl, err := LoadWhitelist()
	if err != nil {
		t.Fatal(err)
	}
	if len(wl.Entries) != 1 || wl.Entries[0] != "~/Library/Caches/Precious" {
		t.Fatalf("expected single entry, got %v", wl)
	}
}

// The whitelist is sacred (rule 11): `~/Library/Caches/yarn` protects the
// real `Yarn` folder — the same folder on APFS. The comparison was
// string-based and Yarn got deleted.
func TestWhitelistMatchesIgnoringLetterCase(t *testing.T) {
	home := newHome(t)
	yarn := seedCache(t, home, "Library/Caches/Yarn", 100)
	wl := filepath.Join(home, "wl")
	os.WriteFile(wl, []byte("~/Library/Caches/yarn\n"), 0o644)
	targets := []Target{{ID: "yarn-cache", Kind: KindDevCache, Label: "Yarn", Path: "~/Library/Caches/Yarn"}}
	opts := Options{WhitelistPath: wl}
	plan, err := PlanWithOpts(context.Background(), targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !plan[0].Whitelisted {
		t.Fatalf("Yarn should be protected by the 'yarn' entry: %+v", plan[0])
	}
	ExecuteWithOpts(context.Background(), plan, false, nil, opts)
	mustExist(t, filepath.Join(yarn, "payload.bin"))
}

// Execution did not re-read the whitelist: a hand-built PlanItem (lib) or an
// entry added between the preview and the YES protected nothing (ADR-008/014).
func TestExecuteRechecksWhitelist(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/Keep", 100)
	wl := filepath.Join(home, "wl")
	targets := []Target{{ID: "keep", Kind: KindUserCache, Label: "Keep", Path: "~/Library/Caches/Keep"}}
	opts := Options{WhitelistPath: wl}
	plan, err := PlanWithOpts(context.Background(), targets, opts) // whitelist still empty
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(wl, []byte("~/Library/Caches/Keep\n"), 0o644) // protected after the preview
	ExecuteWithOpts(context.Background(), plan, false, nil, opts)
	mustExist(t, filepath.Join(cache, "payload.bin"))
}

func TestExecuteFailsClosedWhenWhitelistBreaksAfterPlan(t *testing.T) {
	home := newHome(t)
	cache := seedCache(t, home, "Library/Caches/X", 100)
	wl := filepath.Join(home, "wl")
	targets := []Target{{ID: "x", Kind: KindUserCache, Label: "X", Path: "~/Library/Caches/X"}}
	opts := Options{WhitelistPath: wl}
	plan, _ := PlanWithOpts(context.Background(), targets, opts)
	os.WriteFile(wl, []byte("relative/without/tilde\n"), 0o644) // malformed
	total, _ := ExecuteWithOpts(context.Background(), plan, false, nil, opts)
	if total != 0 {
		t.Fatalf("unreadable whitelist at execution: deleted %d bytes", total)
	}
	mustExist(t, filepath.Join(cache, "payload.bin"))
}

// A broken symlink (dotfiles whose target changed, an iCloud file not
// downloaded) gave ENOENT and became "no whitelist" — fail-open.
func TestDanglingWhitelistSymlinkFailsClosed(t *testing.T) {
	home := newHome(t)
	wl := filepath.Join(home, "wl")
	os.Symlink(filepath.Join(home, "vanished", "whitelist"), wl)
	_, err := PlanWithOpts(context.Background(), DefaultTargets(), Options{WhitelistPath: wl})
	if !errors.Is(err, ErrWhitelistUnreadable) {
		t.Fatalf("a broken symlink should fail closed, err=%v", err)
	}
}

// A whitelist entry that is a symlink protected only the DESTINATION; the
// link itself (inside the cache) got deleted.
func TestWhitelistedSymlinkItselfIsProtected(t *testing.T) {
	home := newHome(t)
	dest := seedCache(t, home, "Library/Logs/real", 10)
	link := filepath.Join(home, "Library", "Caches", "Keep")
	os.MkdirAll(filepath.Dir(link), 0o755)
	os.Symlink(dest, link)
	wl, err := loadWhitelistAt(writeTemp(t, home, "~/Library/Caches/Keep\n"), home)
	if err != nil {
		t.Fatal(err)
	}
	if !wl.Matches("~/Library/Caches/Keep") {
		t.Error("the link itself in the whitelist should be protected")
	}
}

func writeTemp(t *testing.T, dir, content string) string {
	t.Helper()
	p := filepath.Join(dir, "wl-"+t.Name())
	os.WriteFile(p, []byte(content), 0o644)
	return p
}
