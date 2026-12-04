# Security Policy

## Reporting

Report vulnerabilities through GitHub's private channel
(**Security → Report a vulnerability**). Do not open a public issue for
vulnerabilities. Response within 72h.

## Threat model

This software deletes files. The risk classes, in order of severity:

1. **Deletion of user data** (documents, credentials, sessions) — highest
2. **Path sandbox escapes** (symlink/traversal outside the allowed roots)
3. **Deletion of live state** (SQLite DBs in use, transaction locks)
4. **Improper privileged execution** (sudo without specific consent)
5. **Leakage via logs** (sensitive paths in shared logs)
6. **Distribution chain** — whoever controls the repository, the release or
   a CI action controls the code the user runs: `install.sh`
   (correct repo — ADR-020; HTTPS only; fail-closed checksum; body inside
   `main()`), the release (actions pinned by SHA, `govulncheck` on the
   binaries, provenance attestation — ADR-024) and the binary the menu bar
   app executes.
7. **Execution via third-party data** — external tools run over untrusted
   data (`git` in scanned repos — ADR-019; `plutil` on `Info.plist` —
   ADR-015).

## Surface and defenses

See [docs/SAFETY.md](docs/SAFETY.md) — root allowlist, single deletion
funnel, confirmation gate, complete operations.log.

## Support scope

Only the latest version (`releases/latest`).
