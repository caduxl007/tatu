# Releasing

Releases are tag-driven. Pushing a `v*` tag runs the `release` job in
`.github/workflows/ci.yml`, which is the only source of published binaries
and checksums (ADR-024). Never upload binaries by hand.

## Before tagging

- [ ] `main` is green in CI (vet, `go test -race`, govulncheck, build,
      installer test, Swift tests, dry-run smoke)
- [ ] Locally: `gofmt -l .` prints nothing, `go vet ./...` is clean,
      `go test -race ./...` passes, `cd app/TatuBar && swift test` passes
- [ ] `CHANGELOG.md`: move `[Unreleased]` entries under the new
      `[X.Y.Z] - YYYY-MM-DD` heading and update the compare links at the bottom
- [ ] Docs match the code: `README.md`, `docs/SAFETY.md`, new ADRs in
      `docs/DECISIONS.md` for any structural decision
- [ ] The *Pending* list in `docs/DECISIONS.md` was reviewed: nothing in it
      is silently becoming a release blocker
- [ ] No secrets, personal paths or private data in the tree or history
- [ ] Commit author email is the one you want public (use the GitHub noreply
      address if not)

## Tagging

```sh
git tag -s vX.Y.Z -m "vX.Y.Z"    # or an annotated unsigned tag: git tag -a
git push origin vX.Y.Z
```

The job builds `darwin/arm64` and `darwin/amd64`, runs govulncheck on the
binaries, creates the provenance attestation and publishes the release with
`checksums.txt`.

## After the release

- [ ] The release page lists both binaries and `checksums.txt`
- [ ] Clean-machine install works end to end:
      `curl -fsSL https://raw.githubusercontent.com/caduxl007/tatu/main/install.sh | bash`
      then `tatu version` prints the new tag
- [ ] `gh attestation verify <binary> --repo caduxl007/tatu` succeeds
- [ ] `tatu clean --dry-run --json` runs (dry-run only, never a real cleanup
      during release checks)

## First public release (one-time)

- [ ] Repository visibility changed to public
- [ ] *Settings → Code security → Private vulnerability reporting* enabled
      (`SECURITY.md` points reporters there)
- [ ] Topics set (for example `macos`, `cleanup`, `golang`, `cli`, `menubar`)
- [ ] Issues enabled; branch protection on `main` requiring the CI check
- [ ] Release `v0.1.0` published **before** announcing the repo, because the
      install command downloads a release
- [ ] README *Status and limitations* is still accurate (unsigned binaries,
      app built from source)
