# Security Policy

## Supported versions

Only the latest release receives security fixes.

## Reporting a vulnerability

Report it privately through
[GitHub private vulnerability reporting](https://github.com/DemiCloud/nocloud-init/security/advisories/new).
Do not open a public issue.

Include the affected version (`nocloud-init --version`), the distribution, and
steps to reproduce. Remove passwords, password hashes and keys from any
`user-data` you attach.

## Scope

`nocloud-init` runs as root at boot and parses the contents of the CIDATA volume.
Whoever supplies that volume controls the system by design (`runcmd`,
`write_files`, `users`), so that alone is not a vulnerability. Input that escapes
the meaning of its field is, as is any effect from a system with no CIDATA volume.
