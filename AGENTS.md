# nocloud-init — Agent / Contributor Instructions

Exercise independent technical judgment: when a different solution better aligns with industry
standards or upstream specs (RFCs, systemd docs, cloud-init spec), raise concerns and advocate
for it rather than agreeing passively.

## Project

`nocloud-init` is a minimal cloud-init–compatible client implementing the NoCloud datasource. It
detects a CIDATA-labelled ISO 9660 device, mounts it, reads `user-data` and `network-config`, and
applies system configuration deterministically.

- Go 1.26, always `CGO_ENABLED=0`, Linux only (amd64, arm64). Single static binary from `cmd/nocloud-init/`.
- Runs as root at boot, before `systemd-networkd`, as a `oneshot` service. With no CIDATA device it exits cleanly and changes nothing.
- Actions: write networkd `.network`/`.link` files (network-config v1 and v2); update `/etc/resolv.conf` (skipped if a symlink); set hostname (`/etc/hostname` + `sethostname(2)`); update the `/etc/hosts` loopback entry; set a user password via `chpasswd -e` (expects a pre-hashed credential); generate SSH host keys via `ssh-keygen` when missing.

## Layout

- `cmd/nocloud-init/main.go`: CLI flags (`--help`, `--version`, `--install`) and orchestration
- `internal/mount`: CIDATA discovery (`/dev/disk/by-label`), ISO mount/unmount
- `internal/network`: networkd file generation, resolv.conf writer, v1+v2
- `internal/service`: systemd unit install via dbus
- `internal/system`: hostname, `/etc/hosts`, password, SSH keys
- `internal/types`: `UserData`/`NetworkConfig` structs and unmarshaling; fixtures in `testdata/`

## Commands

```bash
make           # build/nocloud-init
make test      # go test ./...
make vet       # go vet ./...
make check     # vet, lint, gofmt, tidy, race tests, govulncheck (what CI runs)
make sizecheck # binary size and linked modules (BASE=ref to compare)
make release   # stripped, trimpath, multi-arch tarballs -> dist/
make clean
```

- Never build into the repo root; use `make` or `go build -o build/nocloud-init ./cmd/nocloud-init/`. `build/` and `dist/` are gitignored.
- Shared targets come from DemiBase (`mk/*.mk`), at the version `go.mod` pins with its `tool` directive; the CI workflow ref in `.github/workflows/ci.yml` is pinned separately. Keep the two in step.

## Contributing

- Run `make test && make vet` before committing; never commit failing tests. Add tests with new logic; update or delete tests when removing functionality.
- Conventional commits: `feat:` `fix:` `refactor:` `docs:` `build:` `chore:`.
- CI runs `make check` and a size report through DemiBase's `go-check` workflow; it must pass before merging to `main`.
- No real names, personal emails, hostnames or home paths in code, tests, fixtures or docs.

## Maintainer workflow (agents)

- Commit after every meaningful change, including one-line fixes.
- Never push unless the user asks.

## Rules

- `CGO_ENABLED=0` with no exceptions; syscalls go through `golang.org/x/sys/unix`.
- Linux only: no Windows or macOS build tags or code paths.
- Version is injected via `-ldflags "-X main.version=..."`; `version`, `commit`, `date`, `builtBy` live in `cmd/nocloud-init/main.go`.
- `types` is the shared data layer any package may import; `service`, `network`, `system` and `mount` must not import each other.
- Tests are pure unit tests: no root, real filesystem or systemd. Keep I/O injectable with path arguments or `*_at` variants (e.g. `updateResolvConfAt`, `updateHostsFileAt`).
- Put YAML fixtures in `internal/types/testdata/` rather than embedding large strings in tests.

## Security

This binary runs as root on every boot. Apply extra scrutiny to changes that write to `/etc/` or `/etc/systemd/network/`, call external binaries (`chpasswd`, `ssh-keygen`), parse untrusted user-data from the CIDATA ISO, or touch mount/unmount logic.

- Validate all external inputs at the boundary (hostname format, address/netmask syntax, MAC strings).
- Never pass unsanitised user-data strings to a shell or `exec.Command`.
