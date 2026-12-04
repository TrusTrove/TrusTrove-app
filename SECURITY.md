# Security Policy

## Supported Versions

TrusTrove is currently in active development and deployed on Stellar testnet only.
No mainnet deployment exists. Smart contracts have not undergone a formal audit.

| Version         | Supported       |
| --------------- | --------------- |
| 0.1.x (testnet) | ✅              |
| mainnet         | ❌ Not deployed |

## Scope

TrusTrove is split across two repositories, each with its own security scope:

- **This repository ([TrusTrove-app](https://github.com/Maxwell316/TrusTrove-app))**
  covers the web frontend (`apps/web`), the indexer/API (`indexer/`), and the
  SDK (`packages/sdk`).
- **[TrusTrove-contract](https://github.com/Maxwell316/TrusTrove-contract)**
  covers the Soroban smart contracts (registry, invoice, escrow, pool).
  Report smart contract vulnerabilities there — see that repository's
  `SECURITY.md` for its reporting process.

The following are in scope for security reports in this repository:

- Authentication bypass or unauthorized access in the indexer/API
- Frontend issues that could cause users to sign unintended transactions
- SDK bugs that produce incorrect transaction construction or signing
- Indexer bugs that misreport on-chain state

The following are out of scope for this repository:

- Smart contract logic errors — report to [TrusTrove-contract](https://github.com/Maxwell316/TrusTrove-contract)
- Stellar protocol-level issues (report to SDF directly)
- Freighter wallet vulnerabilities (report to Freighter team)
- Testnet-only issues with no mainnet impact path
- UI cosmetic bugs

## Reporting a Vulnerability

**Do not open a public GitHub issue for security vulnerabilities.**

Report vulnerabilities by emailing: **security@trusttrove.xyz**
(If this address is not yet active, open a private GitHub Security Advisory
via the Security tab on this repository.)

Include in your report:

- Description of the vulnerability
- Steps to reproduce
- Affected repository and component (e.g. `apps/web`, `indexer/`, `packages/sdk`)
- Potential impact
- Suggested fix if you have one

## Response Timeline

| Action             | Target Time      |
| ------------------ | ---------------- |
| Acknowledgement    | 48 hours         |
| Initial assessment | 5 business days  |
| Fix or mitigation  | 14 business days |

## Disclosure Policy

TrusTrove follows coordinated disclosure. We ask that you give us reasonable
time to assess and address a vulnerability before public disclosure.

We will credit researchers who report valid vulnerabilities in our changelog
unless they prefer to remain anonymous.

## Audit Status

### Dependency advisories

CI enforces `pnpm audit --audit-level=high` in `.github/workflows/ci.yml`.
Exceptions are tracked in `pnpm-workspace.yaml` under `auditConfig.ignoreGhsas`
and `overrides`:

- **Adding an ignore:** Only add an entry to `auditConfig.ignoreGhsas` when an
  advisory cannot be resolved immediately via an upstream upgrade or `overrides`
  pin. Every entry must include an inline comment stating the affected package,
  why it is not exploitable or how it is mitigated in this deployment, an owner,
  and a `Review-by: YYYY-MM-DD` date at most 90 days in the future.
- **Removing an ignore:** Re-check open exceptions before their `Review-by` date
  or when upgrading dependencies. Once `pnpm audit --audit-level=high` passes
  without the exception, remove the GHSA ID and its comment from
  `pnpm-workspace.yaml`.

### Zod collection validation (GHSA-mrhx-c7xc-m3w5)

`apps/web` uses Zod 4.6.7. The SDK retains Zod 3 to preserve its published schema
types; `patches/zod@3.25.76.patch` applies fail-fast handling to oversized
bounded arrays and sets in TypeScript, ESM, and CommonJS entrypoints. Regression
tests verify that element parsers are not run after an upper-bound violation.
Zod 3 has no bounded-map API. The SDK's object schemas do not compose
untrusted collections, and Soroban invoice arrays are parsed item-by-item with
`parseInvoice` in `packages/sdk/src/clients/invoice.ts`. Reassess this exception
if the schema surface changes.

### Next.js image optimization (GHSA-2464-fhr4-w9xw)

`apps/web` runs Next.js 15.5.28 with the default image optimizer enabled and
pins Sharp to `^0.35.5`, the mitigation specified by the Next.js advisory for
the optimizer path. There are no `next/image` component usages in app source,
but the optimizer endpoint remains reachable; retain Sharp's patched minimum
and revisit this mitigation on Next.js or Sharp upgrades.

### Next.js Server Actions (GHSA-p3m5-59mp-jv5r)

There are no `"use server"` files under `apps/web/app` or
`apps/web/components`. The Next.js advisory states apps without Server Actions
are not vulnerable. Remove the audit exception if Server Actions are introduced
before upgrading Next.js.

### Stellar TOML parsing

`@stellar/stellar-sdk` 13.3.0 resolves `stellar.toml` through its public
`StellarToml.Resolver`, limits responses to 100 KiB, then calls `toml.parse`.
The workspace override uses TOML 5.0.1, the fixed release; an SDK compatibility
test exercises the resolver using a local HTTP fixture.

The [TrusTrove-contract](https://github.com/Maxwell316/TrusTrove-contract)
smart contracts have not been formally audited.
Users interact with testnet contracts at their own risk.
A security audit is planned prior to any mainnet deployment.

## Repository malware guard

The `malware-preflight` job scans tracked files before CI installs dependencies,
builds the web app, or runs Go code. A separate `malware-guard` workflow scans
every pull request with the trusted base-branch scanner against a checkout of
the exact proposed commit. It uses a read-only token and does not execute PR
files. It also rejects edits to its scanner or workflow so a PR cannot silently
disable the check.

The scanner blocks editor startup configuration, reported PolinRider loader
hashes and markers, hidden JavaScript after long whitespace, fake fonts,
`node api.js &&` hooks, malformed appended JSON, and npm lifecycle scripts that
need manual review. This is a targeted static check; passing it does not prove
that arbitrary code or a developer machine is malware-free.

Run it locally with `python3 scripts/security/scan_repo.py .` before trusting a
new checkout. It covers tracked files; inspect local untracked files too. Keep
unfamiliar folders in [VS Code Restricted Mode](https://code.visualstudio.com/docs/editing/workspaces/workspace-trust)
until reviewed, since a trusted workspace can run a `runOn: folderOpen` task.
The campaign patterns are described in
[StepSecurity's PolinRider analysis](https://www.stepsecurity.io/blog/polinrider-malware-open-source-pull-requests).

Repository rules should require both `malware-preflight` and the trusted
`malware-guard` check for `main`, alongside the existing frontend and Go checks.
To change the scanner or trusted workflow deliberately, a maintainer must use
a reviewed administrative procedure.

## Important Notice

TrusTrove is experimental software. Do not deposit real funds.
All contracts operate on Stellar testnet with test USDC only.
