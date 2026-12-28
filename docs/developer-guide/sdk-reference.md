# SDK Reference

The TypeScript SDK in `packages/sdk` wraps all Soroban contract calls.
Import from `@trusttrove/sdk` in the monorepo or use the workspace package.

## Runnable example

> A complete, runnable example lives at [`examples/sdk-quickstart/`](../../examples/sdk-quickstart/).
> It is a framework-free Node/TypeScript script that calls
> `RegistryClient.isVerified()`, `PoolClient.getStats()` and
> `InvoiceClient.getByStatus()` against Stellar testnet. From the repo root:
>
> ```bash
> pnpm --filter sdk-quickstart start
> ```

## Setup

```typescript
import { configureSDK } from "@trusttrove/sdk";

configureSDK({
  sorobanRpcUrl: "https://soroban-testnet.stellar.org",
  horizonUrl: "https://horizon-testnet.stellar.org",
  networkPassphrase: "Test SDF Network ; September 2015",
  contractIds: {
    registry: process.env.NEXT_PUBLIC_REGISTRY_CONTRACT_ID!,
    invoice: process.env.NEXT_PUBLIC_INVOICE_CONTRACT_ID!,
    pool: process.env.NEXT_PUBLIC_POOL_CONTRACT_ID!,
    escrow: process.env.NEXT_PUBLIC_ESCROW_CONTRACT_ID!,
  },
  // Optional transaction, polling, retry, fee, and allowance settings (defaults shown):
  txTimeoutSeconds: 30,
  txPollMaxAttempts: 30,
  txPollIntervalMs: 1000,
  retryMaxAttempts: 3,
  retryBaseDelayMs: 1000,
  baseFee: 100, // stroops (100..10_000_000; 1 XLM sanity cap)
  allowanceExpiryLedgers: 535_680, // must not exceed the network's maximum entry TTL
});
```

### Transaction, Polling, Retry, Fee, and Allowance Options

All timing, retry, fee, and allowance parameters are optional on `SDKConfig` and default to the values above:

- **`txTimeoutSeconds`** (`1..3600`, default `30`): Transaction validity window in seconds passed to `TransactionBuilder.setTimeout(...)`.
- **`txPollMaxAttempts`** (`1..1000`, default `30`) & **`txPollIntervalMs`** (`1..60000`, default `1000`): Confirmation polling budget after `sendTransaction`. If `txTimeoutSeconds` is longer than the polling window (`txPollMaxAttempts * txPollIntervalMs`), a transaction can still land on-chain after `TransactionTimeoutError` is thrown. Conversely, polling longer than `txTimeoutSeconds` is pointless because the transaction will already have expired.
- **`retryMaxAttempts`** (`1..20`, default `3`) & **`retryBaseDelayMs`** (`1..60000`, default `1000`): Exponential backoff policy for retryable RPC reads, simulations, and transaction status polls.
- **`baseFee`** (`100..10_000_000`, default `100`): Base inclusion fee per operation in stroops. Enforces `BASE_FEE` (`100`) as the floor and `10_000_000` stroops (1 XLM) as an upper sanity limit to guard against mistyped fees spending real funds.
- **`allowanceExpiryLedgers`** (`1..10_000_000`, default `535_680`): Ledger offset from the latest ledger used when approving token allowances. Must not exceed the network's maximum entry TTL.

Then import the individual clients directly:

```typescript
import {
  RegistryClient,
  InvoiceClient,
  PoolClient,
  EscrowClient,
  TokenClient,
  AgentRegistryClient,
} from "@trusttrove/sdk";

const registry = new RegistryClient(
  process.env.NEXT_PUBLIC_REGISTRY_CONTRACT_ID!,
);
const invoice = new InvoiceClient(process.env.NEXT_PUBLIC_INVOICE_CONTRACT_ID!);
const pool = new PoolClient(process.env.NEXT_PUBLIC_POOL_CONTRACT_ID!);
const escrow = new EscrowClient(process.env.NEXT_PUBLIC_ESCROW_CONTRACT_ID!);
const usdc = TokenClient.forUSDC();
// AgentRegistryClient targets the external Underwrite agent-registry contract
// (deployed from the separate `underwrite-contract` repo), not TrusTrove's own
// issuer/buyer registry. Its contract ID comes from the Underwrite deployment.
const agents = new AgentRegistryClient(
  process.env.NEXT_PUBLIC_AGENT_REGISTRY_CONTRACT_ID!,
);
```

> **Note:** All write methods (`writeContract`) require a `signerPublicKey` argument — the Freighter wallet address that will sign the transaction. All read methods (`readContract`) also require it to build and simulate the transaction.

## Simulation and pagination helpers

Simulations estimate the base and resource fees, footprint, decoded return
value, and authorization entries without preparing, signing, or submitting a
transaction. Successful calls return a `SimulationResult`; rejected
simulations throw `SimulationError`, whose `failureDetails` contains the method
and RPC failure message.

```typescript
const preview = await invoice.simulateTransaction(
  "list_for_financing",
  args,
  signerPublicKey,
);
preview.resourceFeeStroops; // bigint, resource fee only
preview.requiredAuthorization; // Soroban authorization entries
preview.failureDetails; // null on success
```

The invoice and event iterators accept a page-fetch function so applications
can adapt their own cursor-based API. Pass each supplied cursor to the next
request and forward the optional signal to `fetch` (or the chosen transport):

```typescript
import { iterateInvoices, iterateEvents } from "@trusttrove/sdk";

for await (const item of iterateInvoices(
  (cursor, signal) => fetchInvoiceCursorPage(cursor, signal),
  { signal: abortController.signal },
)) {
  // Invoice IDs repeated across overlapping pages are yielded once.
}

for await (const event of iterateEvents(
  (cursor, signal) => fetchEventCursorPage(cursor, signal),
  { signal: abortController.signal },
)) {
  // `event` is an EventEntry.
}
```

Each fetcher returns `{ items, nextCursor }`, where `nextCursor` is a non-empty
string or `null` at the end. Missing/invalid cursors and cursor loops throw;
abort signals stop traversal and are forwarded to the fetcher.

Cash-flow helpers operate entirely on bigint stroops. Discounts round up to a
stroop (matching the web preview), early-repayment refunds are proportional to
the remaining term and round down, and net proceeds equal the initial advance
plus that refund:

```typescript
import {
  calculateAdvance,
  calculateDiscount,
  calculateEarlyRepaymentRefund,
  calculateNetProceeds,
} from "@trusttrove/sdk";

const discount = calculateDiscount(faceValue, discountBps);
const advance = calculateAdvance(faceValue, discountBps);
const refund = calculateEarlyRepaymentRefund(
  discount,
  remainingTerm,
  totalTerm,
);
const proceeds = calculateNetProceeds(advance, refund);
```

---

## Validation and transaction preflight

`validateContractAddress` verifies a contract StrKey, including its checksum
and contract key type. `configureSDK` applies the same check to any non-empty
contract IDs and throws with the invalid field name before the SDK makes RPC
calls. Empty IDs remain permitted for applications that configure contracts
incrementally.

```typescript
import { checkPreflight, validateContractAddress } from "@trusttrove/sdk";

if (!validateContractAddress(contractId)) {
  throw new Error("Invalid contract address");
}

const preflight = await checkPreflight(
  "https://soroban-testnet.stellar.org",
  "Test SDF Network ; September 2015",
  wallet.signTransaction,
);
if (
  !preflight.connectionHealthy ||
  !preflight.networkSupported ||
  !preflight.signingSupported
) {
  throw new Error(preflight.errors.join("; "));
}
```

Preflight checks the RPC health endpoint, supports public and test networks,
and verifies that a wallet signing function is available. It does not invoke
the wallet or sign, submit, or mutate any transaction.

## Invoice status and receipt events

`invoiceStatusTransitionMap` is the canonical invoice lifecycle map.
`allowedActions(status, role)` returns the actions exposed for an issuer or
buyer. After a successful Soroban transaction, pass the response from
`rpc.Server.getTransaction` to `parseContractEvents`; each result includes its
contract ID, decoded topics and data, and the original XDR event (including for
event names the SDK does not recognize).

```typescript
import {
  allowedActions,
  invoiceStatusTransitionMap,
  parseContractEvents,
} from "@trusttrove/sdk";
import { rpc } from "@stellar/stellar-sdk";

const rpcServer = new rpc.Server("https://soroban-testnet.stellar.org");
const nextStatuses = invoiceStatusTransitionMap.get("Listed"); // Funded, Defaulted
const actions = allowedActions("Listed", "buyer"); // viewStatus, fundInvoice
const transaction = await rpcServer.getTransaction(transactionHash);
const events = parseContractEvents(transaction);
```

---

## Read-only client factory

Analytics and other read-only consumers can skip the global setup above and
call `createReadOnlyClient` with an explicit network and RPC endpoint. The
returned clients carry their own network configuration, so they do not depend
on (or mutate) `configureSDK` state, and their types omit every write method.

```typescript
import { createReadOnlyClient } from "@trusttrove/sdk";

const readers = createReadOnlyClient({
  network: "testnet", // "testnet" | "mainnet" | "custom"
  rpcUrl: "https://soroban-testnet.stellar.org",
  contractIds: {
    pool: process.env.NEXT_PUBLIC_POOL_CONTRACT_ID!,
    invoice: process.env.NEXT_PUBLIC_INVOICE_CONTRACT_ID!,
  },
});

const stats = await readers.pool.getStats(publicKey);
const invoices = await readers.invoice.getByStatus("Funded", publicKey);
// readers.pool.deposit(...) is not part of the type.
```

| Field               | Description                                                                       |
| ------------------- | --------------------------------------------------------------------------------- |
| `network`           | Required. `testnet`, `mainnet`, or `custom` (which requires `networkPassphrase`). |
| `rpcUrl`            | Required. Soroban RPC endpoint to read from; must be an http(s) URL.              |
| `networkPassphrase` | Optional for presets, required for `custom`.                                      |
| `contractIds`       | Optional per-contract overrides. Missing IDs fall back to the active SDK config.  |
| `usdc`              | Optional USDC issuer/asset override used to derive the token contract ID.         |

Each client is created lazily on first access, so a contract that is never read
never needs an ID. Available readers are `registry`, `invoice`, `pool`,
`escrow`, `token`, and `agentRegistry`; each exposes only its `get*` methods.

---

## Registry Client

```typescript
// Check if an address is verified
const verified = await registry.isVerified(publicKey, signerPublicKey);

// Get a full profile
const profile = await registry.getProfile(publicKey, signerPublicKey);
// profile.address, profile.role ("issuer" | "buyer"), profile.verified, profile.registeredAt

// Register as issuer (requires Freighter signature)
const txHash = await registry.registerIssuer(
  publicKey,
  { company: "Acme Ltd", country: "NG" },
  signerPublicKey,
);

// Register as buyer
await registry.registerBuyer(
  publicKey,
  { company: "Buyer Corp", country: "US" },
  signerPublicKey,
);

// Revoke an address (admin only)
await registry.revoke(publicKey, signerPublicKey);
```

---

## Agent Registry Client

`AgentRegistryClient` (`packages/sdk/src/clients/agentRegistry.ts`) reads from
Underwrite's external **agent-registry** contract (deployed from the separate
`underwrite-contract` repo) — not TrusTrove's own issuer/buyer `RegistryClient`.
This is the client to use when inspecting the Underwrite agent that attested an
invoice via `invoice_contract.submit_attestation`: the invoice's
`attestationAgentId` field gives you the `agentId` to look up here.

```typescript
import { AgentRegistryClient } from "@trusttrove/sdk";

const agents = new AgentRegistryClient(
  process.env.NEXT_PUBLIC_AGENT_REGISTRY_CONTRACT_ID!,
);

// Look up the agent that attested an invoice
const agent = await agents.getAgent("agent_underwrite", signerPublicKey);
console.log(agent.active); // true — authorized to attest
```

The returned `Agent` object has the following shape:

```typescript
interface Agent {
  agentId: string; // on-chain Symbol identifier, e.g. "agent_underwrite"
  pubkey: string; // Stellar public key registered for this agent
  active: boolean; // whether the agent is currently authorized to attest
  registeredAt: number; // Unix timestamp (seconds) of registration
}
```

> **Note:** `getAgent` is a read-only (simulated) call with no on-chain side
> effects, and `AgentRegistryClient` exposes no `initialize` method.
> Attestations are submitted through `InvoiceClient.submitAttestation` (see
> Invoice Client below).

---

## Invoice Client

```typescript
// Create an invoice
const txHash = await invoice.create(
  issuerPublicKey,
  buyerPublicKey,
  BigInt(10_000_000_000), // 1000 USDC in stroops
  Math.floor(Date.now() / 1000) + 60 * 24 * 60 * 60, // 60 days
  fundingAssetContractId, // C... Stellar Asset Contract (e.g. USDC SAC)
  signerPublicKey,
  memoHashHex, // optional 64-character hex SHA-256 document hash
);

// Record an Underwrite agent's off-chain attestation (returns tx hash).
// Required before listForFinancing, which otherwise fails with
// VerificationRequired.
const attestationTx = await invoice.submitAttestation(
  invoiceIdHex,
  attestationPayload, // Uint8Array
  signature65Bytes, // Uint8Array, exactly 65 bytes
  signerPublicKey,
);

// List for financing
await invoice.listForFinancing(invoiceIdHex, 200, signerPublicKey); // 200 bps = 2%

// Advance invoice lifecycle
await invoice.markShipped(invoiceIdHex, signerPublicKey);
await invoice.confirmDelivery(invoiceIdHex, confirmerAddress, signerPublicKey);
await invoice.repay(invoiceIdHex, signerPublicKey);
await invoice.triggerDefault(invoiceIdHex, signerPublicKey);

// Read invoices
const inv = await invoice.get(invoiceIdHex, signerPublicKey);
const byIssuer = await invoice.getByIssuer(issuerPublicKey, signerPublicKey);
const byBuyer = await invoice.getByBuyer(buyerPublicKey, signerPublicKey);
const listed = await invoice.getByStatus("Listed", signerPublicKey);
```

The returned `Invoice` object has the following shape:

```typescript
interface Invoice {
  id: string; // hex string of BytesN<32>
  issuer: string;
  buyer: string;
  faceValue: bigint; // in stroops
  asset: "USDC" | "XLM";
  discountBps: number;
  fundedAmount: bigint;
  dueDate: number; // Unix timestamp (seconds)
  status: InvoiceStatus; // "Created" | "Listed" | "Funded" | "Active" | "Confirmed" | "Repaid" | "Defaulted"
  createdAt: number;
  fundedAt: number | null;
  shippedAt: number | null;
  issuerConfirmed: boolean;
  buyerConfirmed: boolean;
  buyerConfirmedAt: number | null;
  repaidAt: number | null;
}
```

---

## Pool Client

```typescript
// Get pool stats
const stats = await pool.getStats(signerPublicKey);
// stats.availableLiquidity   — bigint, in stroops
// stats.totalDeposits        — bigint
// stats.totalFunded          — bigint
// stats.utilizationRateBps   — number
// stats.totalYieldDistributed — bigint
// stats.activeInvoiceCount   — number

// Get utilization rate as a standalone call
const rateBps = await pool.getUtilizationRate(signerPublicKey);

// Before deposit or any other pool/invoice operation that transfers USDC,
// ensure the target contract has sufficient token allowance (see Token Client below).
await usdc.allowance(
  lpPublicKey,
  process.env.NEXT_PUBLIC_POOL_CONTRACT_ID!,
  signerPublicKey,
);
await usdc.approve(
  lpPublicKey,
  process.env.NEXT_PUBLIC_POOL_CONTRACT_ID!,
  BigInt(1_000_000_000_000),
  expirationLedger,
  signerPublicKey,
);

// Deposit USDC (returns tx hash)
const txHash = await pool.deposit(
  lpPublicKey,
  BigInt(1_000_000_000_000),
  signerPublicKey,
);

// Withdraw by share amount
await pool.withdraw(lpPublicKey, shareAmount, signerPublicKey);

// Get LP position
const position = await pool.getLPPosition(lpPublicKey, signerPublicKey);
// position.shares        — bigint
// position.usdcValue     — bigint, current USDC value of shares
// position.yieldEarned   — bigint
// position.depositCount  — number

// Fund an invoice from pool liquidity
await pool.fundInvoice(invoiceIdHex, signerPublicKey);

// Record a repayment back into the pool
await pool.receiveRepayment(invoiceIdHex, repaymentAmount, signerPublicKey);

// Handle an invoice default (normally called internally by triggerDefault)
await pool.handleDefault(invoiceIdHex, signerPublicKey);
```

---

## Token Client

`TokenClient` wraps the USDC Stellar Asset Contract (SAC) allowance methods. USDC deposits and repayments call `transfer_from` through the pool or invoice contract, so the spender must be approved before the financial operation is submitted. The web app's `useTokenAllowance` hook performs this check automatically.

```typescript
import { TokenClient } from "@trusttrove/sdk";

const usdc = TokenClient.forUSDC();
const allowance = await usdc.allowance(
  userPublicKey,
  spenderContractId,
  signerPublicKey,
);

if (allowance < amount) {
  const latestLedger = await server.getLatestLedger();
  await usdc.approve(
    userPublicKey,
    spenderContractId,
    amount,
    latestLedger.sequence + 535_680,
    signerPublicKey,
  );
}
```

- `TokenClient.forUSDC()` derives the configured USDC SAC contract ID.
- `allowance(from, spender, signerPublicKey)` reads the current allowance in stroops.
- `approve(from, spender, amount, expirationLedger, signerPublicKey)` submits the approval transaction.
- Use the pool contract as `spenderContractId` for deposits and the invoice contract for repayments. In the web app, see `useTokenAllowance` for the reusable implementation.

---

## Escrow Client

```typescript
// Lock USDC in escrow for an invoice
await escrow.lock(invoiceIdHex, amount, signerPublicKey);

// Release locked funds to the issuer (on successful delivery)
await escrow.releaseToIssuer(invoiceIdHex, signerPublicKey);

// Release funds back to the pool with repayment amount
await escrow.releaseToPool(invoiceIdHex, repaymentAmount, signerPublicKey);

// Handle a default event
await escrow.handleDefault(invoiceIdHex, signerPublicKey);

// Read currently locked amount
const locked = await escrow.getLocked(invoiceIdHex, signerPublicKey);
```

---

## Simulating Transactions

Every client inherits `simulateTransaction` from `BaseContractClient`. Use it to estimate fees and preview return values **without** submitting to the network. This is useful for building confirmation UIs or checking whether a call will succeed.

```typescript
import { nativeToScVal, xdr, Address } from "@stellar/stellar-sdk";

// Simulate a deposit to estimate fees before signing
const simulation = await pool.simulateTransaction(
  "deposit",
  [
    new Address(lpPublicKey).toScVal(),
    nativeToScVal(BigInt(1_000_000_000_000), { type: "u128" }),
  ],
  signerPublicKey,
);

console.log(simulation.functionName); // "deposit"
console.log(simulation.estimatedFeeXlm); // e.g. "0.0001234"
console.log(simulation.expectedResult); // parsed return value (if any)
console.log(simulation.footprintSize); // number of ledger entries touched
```

The return type is:

```typescript
{
  estimatedFeeXlm: string; // total fee (base + resource) in XLM
  functionName: string; // the method name you passed in
  expectedResult: any; // scValToNative() of the retval, or undefined
  footprintSize: number; // read-only + read-write ledger entry count
}
```

`simulateTransaction` throws if the simulation itself fails (e.g. bad arguments, insufficient liquidity), so you can catch errors early before asking the user to sign.

---

## Amount Formatting

All amounts in the SDK are `bigint` in stroops (1 USDC = 10,000,000 stroops). Use these helpers to convert:

```typescript
import { toUsdc, fromUsdc } from "@trusttrove/sdk";

toUsdc(BigInt(10_000_000)); // → "1.00"
fromUsdc("1000.50"); // → BigInt(10005000000)
```

> Never pass `number` to amount arguments — JavaScript numbers cannot represent `u128` values accurately. Always use `BigInt`.

---

## Error Handling

All SDK calls throw on failure. Failures surface as typed errors so consumers
can branch with `instanceof` instead of string-matching `err.message`:

```typescript
import {
  SimulationError,
  MissingReturnValueError,
  TransactionSendError,
  TransactionFailedError,
  TransactionTimeoutError,
} from "@trusttrove/sdk";

try {
  const txHash = await invoice.create(
    issuerPublicKey,
    buyerPublicKey,
    faceValue,
    dueDate,
    fundingAssetContractId,
    signerPublicKey,
    memoHashHex,
  );
  console.log("Created:", txHash);
} catch (err) {
  if (err instanceof SimulationError) {
    // Soroban RPC rejected the simulation for err.method
    console.warn("Simulation failed:", err.method, err.cause);
  } else if (err instanceof MissingReturnValueError) {
    // Simulation succeeded but returned no value for err.method
    console.warn("No return value:", err.method);
  } else if (err instanceof TransactionSendError) {
    // Signed transaction was rejected at submission (err.sorobanError if set)
    console.warn("Send failed:", err.method, err.sorobanError);
  } else if (err instanceof TransactionFailedError) {
    // Transaction was accepted and confirmed as FAILED on-chain
    console.warn("Failed on-chain:", err.method);
  } else if (err instanceof TransactionTimeoutError) {
    // Transaction was sent but confirmation timed out
    console.warn("Timed out, tx hash:", err.txHash);
  } else {
    // Signing error, invalid input, or network error
    console.error(err.message);
  }
}
```

Every typed error records the contract method name it was raised for, and the
simulation- and send-related classes additionally carry the underlying Soroban
error where the RPC returned one.

Reads, simulations and transaction preparation retry transient network errors
up to 3 times with exponential backoff before throwing. Broadcasting a signed
transaction is the exception: a network error there may follow a send the RPC
already accepted, and re-submitting the same XDR would double a funding or
repayment, or land as `tx_bad_seq`. So a failed broadcast surfaces as-is.

The two non-error statuses the RPC can answer with are handled explicitly:

- `TRY_AGAIN_LATER` means the transaction was not queued, so the same signed
  XDR is re-broadcast with exponential backoff until the client's retry policy
  runs out, then `TransactionTryAgainLaterError` is thrown (with `txHash`).
- `DUPLICATE` means the RPC already holds this exact transaction, so it counts
  as submitted and is resolved by polling `txHash` — a repeated submission is
  not reported as a failure.

The policy is configurable per client, and is the second constructor argument
every client inherits from `BaseContractClient`:

```typescript
import { TransactionTryAgainLaterError } from "@trusttrove/sdk";

const invoice = new InvoiceClient(
  process.env.NEXT_PUBLIC_INVOICE_CONTRACT_ID!,
  { maxAttempts: 1, baseDelayMs: 500 }, // defaults: 3 attempts, 1000 ms base
);

try {
  await invoice.repay(invoiceIdHex, signerPublicKey);
} catch (err) {
  if (err instanceof TransactionTryAgainLaterError) {
    // Still congested after err.attempts broadcasts. err.txHash was never
    // queued, so it is safe to re-submit later.
    console.warn("RPC congested:", err.txHash);
  }
}
```
