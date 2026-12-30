---
title: Installation
description: Build the Gas Town fork of the bd CLI from source with the Makefile targets
---

This is Gas Town's fork of beads. Build it from source in a checkout of this
repository at the commit Gas Town pins.

<Warning>
**Never install upstream `bd` over this fork by any channel** — no install
script, Homebrew, npm, bun, mise or `go install`. The fork and upstream give the same migration numbers to different SQL, so whichever binary applies a number first decides what it means, and the other side's file at that number is silently skipped (engdocs/fork-upstream-sync.md).
</Warning>

Town agents use the installed `bd` and never point a locally built binary at
the town database: a locally built `bd` can carry a newer schema than the
installed one and migrate the town database past it
(`.gastown/directives/_common.md`). Use a temporary database directory for
anything you build.

## Build dependencies

- **Go** — the toolchain version declared in `go.mod`.
- **C compiler** (CGO): gcc or clang on macOS and Linux; a GCC-compatible
  MinGW-w64/MSYS2 toolchain targeting `windows-gnu` on Windows. The Makefile
  picks up `CC` or `WINDOWS_CGO_BINS` if the compiler is not on `PATH`.
- **zstd headers** — macOS: `brew install zstd`; Debian/Ubuntu:
  `sudo apt-get install -y libzstd-dev`; Fedora/RHEL:
  `sudo dnf install -y libzstd-devel`.

ICU is not required: every build uses the `gms_pure_go` tag, which selects
Go's stdlib `regexp` instead of ICU (`engdocs/ICU-POLICY.md`).

## Make targets

Run these from a checkout of this fork at the commit you want to install:

| Target | What it does |
|--------|--------------|
| `make build` | Builds `./bd` with `gms_pure_go` and commit ldflags |
| `make install` | Builds, then installs `bd` and the `beads` alias into `INSTALL_DIR` (default `~/.local/bin`); refuses when the branch is not up to date with `origin/main` |
| `make install-force` | Same as `make install`, skipping the `origin/main` check |
| `make safe-install` | For unattended rebuilds: also refuses to run off `main` and refuses to move the installed binary backwards or sideways in commit history |

Do not use `go build`, `go install` or `go run` by hand to produce a working
binary: those skip the required `gms_pure_go` tag and the Makefile's ldflags
(`build-docs.md`). `make doctor-build` prints a diagnostic of the build
environment.

## Verify

```bash
bd version
bd help
```

## Next steps

1. **Initialize a project**: `cd your-project && bd init`
2. **Learn the basics**: [Quick Start](/getting-started/quickstart)
3. **Configure your agent**: [IDE Setup](/getting-started/ide-setup)
4. **Upgrade later**: [Upgrading](/getting-started/upgrading)
