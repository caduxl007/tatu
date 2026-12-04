# Contributing

## Golden rule

This project deletes files on users' machines. When in doubt, err on the
side of NOT deleting. Read [docs/SAFETY.md](docs/SAFETY.md) before your
first PR — it is a contract, not a suggestion.

## PR checklist

- [ ] `make vet test fmt` passing locally
- [ ] Changing a deletion path? Read docs/SAFETY.md item by item and
      say in the PR which layers you touched
- [ ] New cleanup target? It must: be rebuildable OR go to the Trash,
      pass `core.ValidateCleanPath`, and have a refusal test
- [ ] Visible behavior change? Update CHANGELOG.md
- [ ] Structural decision? New ADR in docs/DECISIONS.md

## Workflow

1. Fork → branch `feat/...` or `fix/...`
2. Commits following Conventional Commits (`feat:`, `fix:`, `docs:`, `sec:`)
3. PR describing the *why*; the *what* is in the diff
4. SemVer versioning via `vX.Y.Z` tags; CHANGELOG maintained by hand
   (release steps: [docs/RELEASING.md](docs/RELEASING.md))
5. Code comments, docs, CLI/app messages and commit messages are in English

## What will never be accepted

- `os.RemoveAll` outside the `core` funnel
- Vendor-glob targets (`~/Library/Caches/Adobe*` matches sibling apps by mistake)
- "Just one more flag" for edge cases: a better default > a knob
- Deleting a live SQLite DB, Software Update staging, anything under `/System`
