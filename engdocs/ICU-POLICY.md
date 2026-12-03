# ICU Regex Policy

## The rule

**`bd` never ships with an ICU runtime dependency. Every binary built for users
uses Go's stdlib `regexp` through the `gms_pure_go` build tag.** Do not remove,
conditionally skip or override `gms_pure_go` in a build target, release
workflow or install script.

## Why

`go-mysql-server`, the SQL engine pulled in through Dolt, uses ICU for
MySQL-compatible `REGEXP` by default. `bd` never uses SQL `REGEXP`, so ICU adds
nothing and breaks portability:

| Platform | Problem without `gms_pure_go` |
|---|---|
| Linux | The binary links one `libicui18n.so.NN` and crashes on distros with another |
| macOS | ICU is keg-only in Homebrew; `go install` fails without `CGO_CFLAGS`/`CGO_LDFLAGS` |
| Windows | The ICU headers are missing, so CGO builds fail |

`-tags gms_pure_go` makes `go-mysql-server` use Go's `regexp`. CGO and ICU are
independent: `CGO_ENABLED=1` with the tag is what releases ship (no ICU);
without the tag ICU is linked (test-only, see below); `CGO_ENABLED=0` builds a
server-mode-only binary through the nocgo stubs (the release config has one such
target).

Trade-off: Go's RE2 syntax lacks backreferences and lookaround, which matters
only if a feature ever needs SQL `REGEXP`; revisit this policy then.

## Where the tag must be set

Every path that builds or tests code: `Makefile` (`BUILD_TAGS := gms_pure_go`),
`.goreleaser.yml`, `scripts/install.sh`, `install.ps1`, and the workflows
(`pr.yml`, `pr-risk.yml`, `main.yml`, `release.yml`, `nightly.yml`,
`cross-version-smoke.yml`, `regression.yml`).

For a shell script the canonical way is to source `.buildflags`: it defaults
`CGO_ENABLED=1` (a caller's explicit `CGO_ENABLED=0` wins) and puts
`-tags=gms_pure_go` in `GOFLAGS`, so later bare `go` calls comply. Makefile
targets pass `-tags "$(BUILD_TAGS)"`; workflow YAML passes `-tags gms_pure_go`.

## Enforcement

- **Source time:** `scripts/check-build-tags.sh` (the `Check build-tag policy`
  job, and `make ci-pr-policy`) fails when a tracked script, workflow, git hook
  or the Makefile has a `go build|test|run|generate|install` that carries no
  `gms_pure_go` tag, is not in a file that sources `.buildflags`, does not use a
  variable holding the tag, and is not a third-party `go install X@version`.
  A file that tests the ICU path opts out with `# build-tags: allow-bare` in
  its first five lines; `scripts/test-cgo.sh` and `scripts/test-icu-path.sh`
  are exempt by name.
- **Build time:** `scripts/verify-cgo.sh`, a GoReleaser post-hook, fails the
  release if the binary links `libicu` (`readelf -d` and `ldd` on Linux,
  `otool -L` on macOS).

## The one place the tag is omitted

`scripts/test-icu-path.sh` (`make test-icu-path`) deliberately builds without
the tag so a maintainer can exercise the ICU path on demand; it is not part of
normal validation. `scripts/test-cgo.sh` is a deprecated shim that forwards to
it. Only that script needs `libicu-dev`; release and CI builds must not depend on
ICU being installed.

## `go install`

A `replace` directive in `go.mod` is ignored by `go install pkg@version`, so a
fork of `go-mysql-server` cannot fix `go install`, and upstream declined to
change the default. Two modes are supported
([installation](../docs/getting-started/installation.md)):

1. `CGO_ENABLED=0 go install .../cmd/bd@latest`: server-mode-only binary, no C
   compiler, needs an external `dolt sql-server`.
2. `CGO_ENABLED=1 GOFLAGS=-tags=gms_pure_go go install ...`: needs a C compiler,
   not libicu.

## Mistakes to avoid

1. Adding ICU flags to `.buildflags` or the Makefile; the tag makes them
   unnecessary.
2. Dropping `gms_pure_go` from a build target; the post-build check catches it,
   but do not do it.
3. Installing `libicu-dev` in a release or CI test workflow.
4. Treating CGO as ICU. Not verified: which code still needs CGO now that the
   embedded Dolt backend is gone (be-xu2.2); `.buildflags` and the installation
   page still describe an embedded mode.

See also [CONTRIBUTING.md](../CONTRIBUTING.md).
