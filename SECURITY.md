# Security Policy

## Supported versions

Only the latest tagged release is supported with security fixes. While
the project is pre-1.0, that means the latest `v0.x` tag. No tag exists
yet, so until `v0.1.0` ships there is no supported version.

| Version   | Supported          |
| --------- | ------------------ |
| latest v0.x | :white_check_mark: |
| < v0.1.0  | :x: (untagged development snapshots are unsupported) |

Once `v1.0.0` ships, the latest `v1.x` minor is supported; older minors
receive fixes only for severe issues.

## Reporting a vulnerability

**Do not open a public issue.** Report vulnerabilities privately through
GitHub's Private Vulnerability Reporting: on the repository page, go to
**Security → Report a vulnerability**. That opens a private advisory
visible only to the maintainer and you.

Please include:

- The affected version or commit and the component involved.
- Steps to reproduce, ideally a minimal program or test.
- The impact as you see it (what an attacker could do with it).

You can expect an acknowledgment **within 3 business days** and a fix
or a plan within a reasonable window after that, depending on severity.
We follow coordinated disclosure: please give the maintainer time to fix
and release before disclosing publicly — 90 days by default, or sooner
once a fixed release exists.

## Scope

This library is paper-trading only: it holds no credentials and places
no real orders. The root package makes no network calls (the `feed`
subpackage dials the public Binance streams). The most relevant risk classes
are incorrect simulation (fills, fees, PnL) and unsafe concurrent use.
Reports about live-trading behavior are out of scope — there is no live
trading code in this repository by design.
