# @trusttrove/sdk

TypeScript SDK for TrusTrove Decentralized Trade Finance on Stellar and Soroban.

## Explorer URL Helper

The SDK exports a network-aware explorer URL helper, `getExplorerUrl`, for generating safe Stellar Expert links for transactions, accounts, and contracts.

### Usage

```ts
import { getExplorerUrl } from "@trusttrove/sdk";

// Generate a testnet transaction link
const txUrl = getExplorerUrl("testnet", "transaction", "1234567890abcdef");

// Generate a mainnet account link
const accountUrl = getExplorerUrl(
  "mainnet",
  "account",
  "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN7",
);

// Generate a contract link with safe identifier encoding
const contractUrl = getExplorerUrl(
  "futurenet",
  "contract",
  "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS",
);
```

## Creating an Invoice

`InvoiceClient.create` encodes the funding-asset contract and optional document memo required by the invoice contract.

```ts
import { configureSDK, InvoiceClient } from "@trusttrove/sdk";

configureSDK({
  networkPassphrase: "Test SDF Network ; September 2015",
  contractIds: { invoice: invoiceContractId },
});

const invoice = new InvoiceClient(invoiceContractId);
const txHash = await invoice.create(
  issuerPublicKey,
  buyerPublicKey,
  100_000_000n, // 10 USDC in stroops
  Math.floor(Date.now() / 1000) + 30 * 24 * 60 * 60,
  usdcSacContractId, // Stellar Asset Contract address (C...)
  signerPublicKey, // must be the registered issuer
  memoHashHex, // optional: 64-character hexadecimal document hash
);
```

Omit `memoHashHex` to store no memo (`None`). Passing an empty or malformed hash, or a funding asset that is not a valid contract address, throws before submission. The signing key is used only for authorization and is not an on-chain `create` argument.

### Validation & Error Handling

- **Supported Networks**: `mainnet`, `testnet`, `futurenet`, `pubnet`. Unsupported network names throw an error.
- **Supported Item Types**: `transaction`, `account`, `contract`.
- **Sanitization**: Identifiers are checked for emptiness and passed through `encodeURIComponent` to prevent injection.

## Contract ABI Snapshot & Refresh

`src/clients/contractAbi.test.ts` checks every `writeContract` and `readContract` call in `src/clients/*` against the vendored Soroban contract ABI snapshot at `src/clients/__fixtures__/contract-specs.json` (function existence, argument count, `ScVal` types, and `BytesN<N>` lengths).

When contract signatures change in `TrusTrove-contract`, refresh the snapshot from either the generated TypeScript bindings or compiled WASM artifacts:

```bash
# Option 1: From a local TrusTrove-contract checkout (bindings/ts)
pnpm --filter @trusttrove/sdk refresh:specs -- --bindings-dir ../TrusTrove-contract/bindings/ts

# Option 2: From compiled release WASMs via `stellar contract inspect`
pnpm --filter @trusttrove/sdk refresh:specs -- --wasm-dir ../TrusTrove-contract/target/wasm32v1-none/release

# Verify the committed snapshot is up to date without writing
pnpm --filter @trusttrove/sdk refresh:specs -- --bindings-dir ../TrusTrove-contract/bindings/ts --check
```
