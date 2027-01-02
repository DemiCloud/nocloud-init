# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Added

- Security policy, changelog and Dependabot configuration.
- CycloneDX SBOM for each release binary.

### Changed

- Building requires Go 1.26 or later.
- Detailed documentation moved back into the README and `docs/workflow.md`.
- The Makefile and CI use DemiBase's shared targets and checks. `make install`
  still installs the stripped build; the `build-release` target is gone.

### Fixed

- The service now pulls in `network-pre.target`; before, it only started if
  another unit did. Run `nocloud-init --install` again after upgrading.
- The service waits for device probing, so a late CIDATA drive is not skipped.
- `network-config` is applied before `user-data`, so a failure there no longer
  leaves the network unchanged.
- Nameservers and search domains are written to the `.network` files, so they
  apply when `/etc/resolv.conf` belongs to systemd-resolved.
- Static IPv6 subnets in version 1 `network-config` are accepted, also beside
  DHCP.
- NICs are renamed (`set-name`) before networkd starts, not on the next boot.
  The service now has `CAP_NET_ADMIN` and no longer uses `PrivateNetwork=`.
- Bond and bridge members with `set-name` get a `.link` file and are renamed;
  before, they were never attached.

## [1.3.0] - 2026-05-09

### Added

- `users`, `groups`, `write_files` and `runcmd` cloud-config directives.
- `ssh_authorized_keys`, installed as a managed block in `authorized_keys`.
- Timezone and NTP server configuration.
- VLAN and bond devices, MTU, IPv6 `dhcp6` and `gateway6`, and optional
  interfaces in network-config v2.
- Per-interface DNS in network-config v1.
- Multiple addresses per interface.

### Fixed

- A `resolv.conf` symlink is skipped instead of being treated as an error.
- `ssh-keygen` errors include its stderr.

### Security

- Reject newlines in password hashes and sudo rules, and validate the `user`
  field.

## [1.2.0] - 2026-04-25

### Added

- Structured logging, `--strict`, `meta-data` and vfat CIDATA support, and
  `user-data` format detection.

### Changed

- Only pre-hashed passwords are accepted.
- Release platforms are limited to linux/amd64 and linux/arm64.

### Fixed

- DHCP mode in `.network` files, atomic writes under `/etc`, hostname and
  netmask validation, and optional `user-data`.

### Security

- Hardened systemd unit, `noexec,nosuid,nodev` CIDATA mount, and interface name
  and MAC address validation.

## [1.1.0] - 2026-03-15

### Added

- network-config v2, unit tests and CI.

### Changed

- Split into packages under `cmd/` and `internal/`.

## [1.0.5] - 2026-03-12

### Changed

- `network-config` is optional.
- `make release` writes `checksums.txt`.

### Fixed

- Double YAML parse that discarded the original error.
- Password update is skipped when `user` or `password` is absent.

### Security

- Hostname and FQDN are validated before being written.

## [1.0.3] - 2026-03-07

### Changed

- Removed the `hostnamectl` dependency and hardened the systemd service.

## [1.0.2] - 2026-03-07

### Changed

- Release binaries are stripped and carry more version information.

## [1.0.1] - 2026-03-07

### Added

- linux/arm64 builds.

## [1.0.0] - 2026-03-07

### Added

- Initial release.

[Unreleased]: https://github.com/DemiCloud/nocloud-init/compare/v1.3.0...main
[1.3.0]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.3.0
[1.2.0]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.2.0
[1.1.0]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.1.0
[1.0.5]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.0.5
[1.0.3]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.0.3
[1.0.2]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.0.2
[1.0.1]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.0.1
[1.0.0]: https://github.com/DemiCloud/nocloud-init/releases/tag/v1.0.0
