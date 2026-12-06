# Contributing

Thanks for your interest in structalign! This document covers the development
workflow, commit conventions, and the release process.

## Prerequisites

- **Go 1.27+** (the floor set in `go.mod`).
- [`git-cliff`](https://git-cliff.org) — to regenerate `CHANGELOG.md`.
- [`goreleaser`](https://goreleaser.com) — to validate/build releases locally.
- Python 3 + Pillow — only needed to regenerate the README screenshot.

## Development workflow

`main.go` (module root) is a thin entrypoint; the implementation lives in
`pkg/common` (contracts) and `internal/` (loader, align, layout, ui, app, …).
`_example/` holds sample structs used for manual testing and in the docs. The repo
uses `make`; run `make help` to list the targets.

```sh
make build          # -> ./structalign
make ci             # lint, test, and a smoke test against ./_example  (what CI runs)
make help           # list all targets
```

Run `make ci` before pushing — it mirrors the CI jobs. CI also runs the matrix
across Go 1.27.x and stable.

When you change diff or inspect output, refresh the README screenshot:

```sh
make screenshot     # regenerates docs/diff.png (needs python3 + pillow)
```

## Commit messages

Commits follow [Conventional Commits](https://www.conventionalcommits.org). This
is what drives the changelog, so the prefix matters:

| Prefix | Changelog section |
|---|---|
| `feat:` | Added |
| `fix:` | Fixed |
| `perf:` / `refactor:` / `style:` / `revert:` | Changed |
| `deprecate:` | Deprecated |
| `remove:` | Removed |
| `security:` | Security |
| `docs:` | Documentation |
| `chore:` / `ci:` / `build:` / `test:` | (excluded — not user-facing) |

Mark breaking changes with a `!` (e.g. `feat!:`) or a `BREAKING CHANGE:` footer.

## Pull Request Process

1. Branch off `devel` (e.g. `feature/<topic>`); never target `main` directly.
2. Make your change **with tests**, and run `make ci` until it's green.
3. Use [Conventional Commits](https://www.conventionalcommits.org) (see above) so
   the changelog stays accurate.
4. Open the PR against `devel` and fill in the pull-request template. Keep it
   focused — one logical change per PR.
5. CI (lint, build + test across the Go matrix, CodeQL, dependency review) must
   pass; a maintainer then reviews and merges.

## Branching

- `main` — production; every commit is a tagged release.
- `devel` — integration branch and the **default** branch; day-to-day work targets it.
- `feature/*`, `release/*`, `hotfix/*` — short-lived branches, merged through pull requests.

`main` and `devel` are protected: both only change through a pull request.

## Releasing

A release branch carries `devel` into `main` through a pull request, and
[GoReleaser](https://goreleaser.com) (triggered by the tag push) builds the
cross-platform binaries and publishes the GitHub Release. Pull requests are
squash-merged, so `main` and `devel` hold the same content through different
commits. Example for `v0.1.0`:

```sh
# 1. Stamp the changelog for this version on a branch off devel, and merge it
#    into devel through a pull request like any other change.
make release TAG=v0.1.0
git add CHANGELOG.md
git commit -m "chore(release): v0.1.0"

# 2. (Recommended) dry-run the release build locally — no publish.
make release-check          # validate .goreleaser.yaml
make snapshot               # build all artifacts into dist/

# 3. Start the release branch off devel and record main as merged into it;
#    -s ours keeps devel's files exactly as they are.
git fetch origin
git switch -c release/v0.1.0 origin/devel
git merge -s ours origin/main -m "Merge main into release/v0.1.0"

# 4. Open a pull request from the release branch into main and squash-merge it
#    once CI passes.
gh pr create --base main --title "Release v0.1.0"

# 5. Tag the resulting commit on main and push the tag (the tag is what
#    triggers the release).
git fetch origin
git tag -a v0.1.0 -m "v0.1.0" origin/main
git push origin v0.1.0

# 6. Verify.
gh run list --workflow=release.yml
gh release view v0.1.0
```

Step 3 is safe only because nothing reaches `main` except releases cut from
`devel`: `-s ours` would silently drop a change made on `main` alone. There is
no merge back into `devel` afterwards, since `devel` already has everything.

Notes:

- The **tag** (`vX.Y.Z`) is what fires `.github/workflows/release.yml`; without
  the tag push, nothing happens. The version is derived from the tag and
  embedded in the binary (`structalign -version`).
- Release notes are GitHub's native generated notes
  (`changelog.use: github-native` in `.goreleaser.yaml`). The in-repo
  `CHANGELOG.md` is git-cliff-generated and bundled into the release archives.
- `make release` writes a section only for commit types `cliff.toml` keeps
  (`feat`, `fix`, `docs`, ...). When every commit since the last tag is `build`,
  `chore`, `ci` or `test`, it writes nothing: add the section and its compare
  link by hand.
- `GITHUB_TOKEN` is provided automatically by Actions — no secret to configure
  for a binaries-only release.
