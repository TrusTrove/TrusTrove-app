import { readdirSync, readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { Address, nativeToScVal, xdr } from "@stellar/stellar-sdk";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AgentRegistryClient } from "./agentRegistry.js";
import { EscrowClient } from "./escrow.js";
import { InvoiceClient } from "./invoice.js";
import { PoolClient } from "./pool.js";
import { RegistryClient } from "./registry.js";
import { TokenClient } from "./token.js";

vi.mock("../base.js", () => ({
  BaseContractClient: class {
    contractId: string;
    constructor(contractId: string) {
      this.contractId = contractId;
    }
    writeContract = vi.fn().mockResolvedValue("mock-tx-hash");
    readContract = vi.fn().mockResolvedValue([]);
  },
}));

interface ParamSpec {
  name: string;
  type: string;
}

interface ContractSpecEntry {
  source: string;
  unions: Record<string, string[]>;
  structs: Record<string, Record<string, string>>;
  functions: Record<string, ParamSpec[]>;
}

interface ContractSpecsSnapshot {
  schemaVersion: number;
  contracts: Record<string, ContractSpecEntry>;
}

const __dirname = dirname(fileURLToPath(import.meta.url));
const SNAPSHOT_PATH = resolve(__dirname, "__fixtures__/contract-specs.json");
const SPECS: ContractSpecsSnapshot = JSON.parse(
  readFileSync(SNAPSHOT_PATH, "utf8"),
);

function splitTopLevelCommas(input: string): string[] {
  const out: string[] = [];
  let depth = 0;
  let cur = "";
  for (const ch of input) {
    if ("(<[".includes(ch)) depth += 1;
    else if (")>]".includes(ch)) depth -= 1;
    if (ch === "," && depth === 0) {
      out.push(cur.trim());
      cur = "";
    } else {
      cur += ch;
    }
  }
  if (cur.trim()) out.push(cur.trim());
  return out;
}

const PRIMITIVE_SCVAL_SWITCH: Record<string, string> = {
  bool: "scvBool",
  void: "scvVoid",
  u32: "scvU32",
  i32: "scvI32",
  u64: "scvU64",
  i64: "scvI64",
  u128: "scvU128",
  i128: "scvI128",
  u256: "scvU256",
  i256: "scvI256",
  Bytes: "scvBytes",
  String: "scvString",
  Symbol: "scvSymbol",
  Address: "scvAddress",
};

function checkScValMatchesType(
  contract: ContractSpecEntry,
  expectedType: string,
  val: xdr.ScVal,
  label: string,
): string | null {
  const sw = val.switch().name;
  if (expectedType in PRIMITIVE_SCVAL_SWITCH) {
    const want = PRIMITIVE_SCVAL_SWITCH[expectedType];
    return sw === want
      ? null
      : `${label}: expected ${expectedType} (${want}), got ${sw}`;
  }

  const bytesN = expectedType.match(/^BytesN<(\d+)>$/);
  if (bytesN) {
    const len = Number(bytesN[1]);
    if (sw !== "scvBytes") {
      return `${label}: expected ${expectedType} (scvBytes), got ${sw}`;
    }
    const actualLen = val.bytes().length;
    return actualLen === len
      ? null
      : `${label}: expected ${expectedType} (${len} bytes), got ${actualLen} bytes`;
  }

  if (expectedType.startsWith("Option<") && expectedType.endsWith(">")) {
    if (sw === "scvVoid") return null;
    return checkScValMatchesType(
      contract,
      expectedType.slice(7, -1),
      val,
      label,
    );
  }

  if (expectedType.startsWith("Vec<") && expectedType.endsWith(">")) {
    if (sw !== "scvVec") {
      return `${label}: expected ${expectedType} (scvVec), got ${sw}`;
    }
    const inner = expectedType.slice(4, -1);
    for (const [idx, el] of (val.vec() ?? []).entries()) {
      const err = checkScValMatchesType(
        contract,
        inner,
        el,
        `${label}[${idx}]`,
      );
      if (err) return err;
    }
    return null;
  }

  if (expectedType.startsWith("Map<") && expectedType.endsWith(">")) {
    if (sw !== "scvMap") {
      return `${label}: expected ${expectedType} (scvMap), got ${sw}`;
    }
    const [kType, vType] = splitTopLevelCommas(expectedType.slice(4, -1));
    for (const [idx, entry] of (val.map() ?? []).entries()) {
      const kErr = checkScValMatchesType(
        contract,
        kType,
        entry.key(),
        `${label}[${idx}].key`,
      );
      if (kErr) return kErr;
      const vErr = checkScValMatchesType(
        contract,
        vType,
        entry.val(),
        `${label}[${idx}].val`,
      );
      if (vErr) return vErr;
    }
    return null;
  }

  if (expectedType.startsWith("Tuple<") && expectedType.endsWith(">")) {
    if (sw !== "scvVec") {
      return `${label}: expected ${expectedType} (scvVec tuple), got ${sw}`;
    }
    const parts = splitTopLevelCommas(expectedType.slice(6, -1));
    const vec = val.vec() ?? [];
    if (vec.length !== parts.length) {
      return `${label}: expected tuple of ${parts.length} items, got ${vec.length}`;
    }
    for (let i = 0; i < parts.length; i += 1) {
      const err = checkScValMatchesType(
        contract,
        parts[i],
        vec[i],
        `${label}[${i}]`,
      );
      if (err) return err;
    }
    return null;
  }

  if (expectedType in contract.unions) {
    if (sw !== "scvVec") {
      return `${label}: expected Soroban union ${expectedType} (scvVec), got ${sw}`;
    }
    const vec = val.vec() ?? [];
    if (vec.length === 0 || vec[0].switch().name !== "scvSymbol") {
      return `${label}: expected union ${expectedType} leading scvSymbol tag`;
    }
    const tag = vec[0].sym().toString();
    return contract.unions[expectedType].includes(tag)
      ? null
      : `${label}: unknown ${expectedType} union tag "${tag}"`;
  }

  return `${label}: unsupported spec type "${expectedType}"`;
}

export function validateContractCall(
  specs: ContractSpecsSnapshot,
  contractKey: string,
  method: string,
  args: xdr.ScVal[],
): string[] {
  const contract = specs.contracts[contractKey];
  if (!contract) return [`unknown contract "${contractKey}"`];
  const fnParams = contract.functions[method];
  if (!fnParams) {
    return [
      `${contractKey}.${method}: unknown contract function (not present in ${contract.source})`,
    ];
  }
  if (args.length !== fnParams.length) {
    return [
      `${contractKey}.${method}: expected ${fnParams.length} argument(s) (${fnParams.map((p) => `${p.name}: ${p.type}`).join(", ")}), got ${args.length}`,
    ];
  }
  const errors: string[] = [];
  for (let i = 0; i < fnParams.length; i += 1) {
    const err = checkScValMatchesType(
      contract,
      fnParams[i].type,
      args[i],
      `${contractKey}.${method} arg[${i}] (${fnParams[i].name})`,
    );
    if (err) errors.push(err);
  }
  return errors;
}

const FILE_TO_CONTRACT_KEY: Record<string, string> = {
  "invoice.ts": "invoice",
  "escrow.ts": "escrow",
  "pool.ts": "pool",
  "registry.ts": "registry",
  "token.ts": "token",
  "agentRegistry.ts": "agent_registry",
};

/**
 * Pre-existing SDK-to-contract drift tracked by dedicated follow-up issues
 * (#1409, #1411, #1412, #1413). Any new drift outside this set fails CI, and
 * once an issue lands, its entry MUST be removed from this ratcheting map.
 */
const KNOWN_ABI_DRIFT: Record<string, string> = {
  "invoice.initialize": "unknown contract function",
  "invoice.create": "expected 6 argument(s)",
  "invoice.get_by_status": "expected 3 argument(s)",
  "invoice.get_by_issuer": "expected 3 argument(s)",
  "invoice.get_by_buyer": "expected 3 argument(s)",
  "escrow.initialize": "unknown contract function",
  "escrow.lock": "expected 3 argument(s)",
  "escrow.release_to_issuer": "expected 2 argument(s)",
  "escrow.handle_default": "expected 2 argument(s)",
  "pool.initialize": "unknown contract function",
  "registry.initialize": "unknown contract function",
};

function discoverClientCallSites(): Map<string, Set<string>> {
  const found = new Map<string, Set<string>>();
  for (const file of readdirSync(__dirname)) {
    if (!file.endsWith(".ts") || file.endsWith(".test.ts")) continue;
    const contractKey = FILE_TO_CONTRACT_KEY[file];
    if (!contractKey) {
      throw new Error(
        `Unmapped SDK client file "${file}" — register its contract key in contractAbi.test.ts`,
      );
    }
    const src = readFileSync(resolve(__dirname, file), "utf8");
    const callRe = /this\.(?:writeContract|readContract)\(\s*["']([^"']+)["']/g;
    const methods = new Set<string>();
    let m: RegExpExecArray | null;
    while ((m = callRe.exec(src)) !== null) {
      methods.add(m[1]);
    }
    found.set(contractKey, methods);
  }
  return found;
}

interface RecordedCall {
  contractKey: string;
  method: string;
  args: xdr.ScVal[];
}

describe("SDK client calls match vendored Soroban contract ABI (#1420)", () => {
  const ACCOUNT = "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB";
  const CONTRACT_ID =
    "CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABSC4";
  const INVOICE_ID_HEX = "ab".repeat(32);

  let recorded: RecordedCall[];

  function captureFrom(contractKey: string, client: unknown) {
    const c = client as {
      writeContract: ReturnType<typeof vi.fn>;
      readContract: ReturnType<typeof vi.fn>;
    };
    for (const [method, args] of c.writeContract.mock.calls) {
      recorded.push({ contractKey, method, args });
    }
    for (const [method, args] of c.readContract.mock.calls) {
      recorded.push({ contractKey, method, args });
    }
  }

  beforeEach(async () => {
    recorded = [];

    const invoice = new InvoiceClient(CONTRACT_ID);
    await invoice.initialize(ACCOUNT, CONTRACT_ID, ACCOUNT);
    await invoice.create(ACCOUNT, ACCOUNT, 1_000_000n, 1_750_000_000, ACCOUNT);
    await invoice.submitAttestation(
      INVOICE_ID_HEX,
      new Uint8Array([1, 2, 3]),
      new Uint8Array(65).fill(7),
      ACCOUNT,
    );
    await invoice.listForFinancing(INVOICE_ID_HEX, 500, ACCOUNT);
    await invoice.expireListing(INVOICE_ID_HEX, ACCOUNT, ACCOUNT);
    await invoice.getExpiryWindow(ACCOUNT);
    await invoice.markShipped(INVOICE_ID_HEX, ACCOUNT);
    await invoice.confirmDelivery(INVOICE_ID_HEX, ACCOUNT, ACCOUNT);
    await invoice.repay(INVOICE_ID_HEX, ACCOUNT);
    await invoice.triggerDefault(INVOICE_ID_HEX, ACCOUNT);
    await invoice.get(INVOICE_ID_HEX, ACCOUNT);
    await invoice.getByStatus("Funded", ACCOUNT);
    await invoice.getByIssuer(ACCOUNT, ACCOUNT);
    await invoice.getByBuyer(ACCOUNT, ACCOUNT);
    captureFrom("invoice", invoice);

    const escrow = new EscrowClient(CONTRACT_ID);
    await escrow.initialize(ACCOUNT, ACCOUNT);
    await escrow.lock(INVOICE_ID_HEX, 500_000n, ACCOUNT);
    await escrow.releaseToIssuer(INVOICE_ID_HEX, ACCOUNT);
    await escrow.releaseToPool(INVOICE_ID_HEX, 500_000n, ACCOUNT);
    await escrow.handleDefault(INVOICE_ID_HEX, ACCOUNT);
    await escrow.getLocked(INVOICE_ID_HEX, ACCOUNT);
    captureFrom("escrow", escrow);

    const pool = new PoolClient(CONTRACT_ID);
    await pool.initialize(ACCOUNT, ACCOUNT);
    await pool.deposit(ACCOUNT, 1_000_000n, ACCOUNT);
    await pool.withdraw(ACCOUNT, 250_000n, ACCOUNT);
    await pool.fundInvoice(INVOICE_ID_HEX, ACCOUNT);
    await pool.receiveRepayment(INVOICE_ID_HEX, 1_000_000n, ACCOUNT);
    await pool.handleDefault(INVOICE_ID_HEX, ACCOUNT);
    await pool.getStats(ACCOUNT);
    await pool.getLPPosition(ACCOUNT, ACCOUNT);
    await pool.getUtilizationRate(ACCOUNT);
    captureFrom("pool", pool);

    const registry = new RegistryClient(CONTRACT_ID);
    await registry.initialize(ACCOUNT, ACCOUNT);
    await registry.registerIssuer(ACCOUNT, { name: "Acme" }, ACCOUNT);
    await registry.registerBuyer(ACCOUNT, { name: "Buyer" }, ACCOUNT);
    await registry.isVerified(ACCOUNT, ACCOUNT);
    await registry.getProfile(ACCOUNT, ACCOUNT);
    await registry.revoke(ACCOUNT, ACCOUNT);
    captureFrom("registry", registry);

    const token = new TokenClient(CONTRACT_ID);
    await token.allowance(ACCOUNT, CONTRACT_ID, ACCOUNT);
    await token.approve(ACCOUNT, CONTRACT_ID, 5_000_000n, 999_999, ACCOUNT);
    captureFrom("token", token);

    const agentRegistry = new AgentRegistryClient(CONTRACT_ID);
    await agentRegistry.getAgent("agent_underwrite", ACCOUNT);
    captureFrom("agent_registry", agentRegistry);
  });

  it("exercises every writeContract/readContract call site in packages/sdk/src/clients", () => {
    const discovered = discoverClientCallSites();
    for (const [contractKey, methods] of discovered.entries()) {
      const seen = new Set(
        recorded
          .filter((r) => r.contractKey === contractKey)
          .map((r) => r.method),
      );
      for (const method of methods) {
        expect(
          seen.has(method),
          `${contractKey}.${method} is called in src/clients but missing from contractAbi.test.ts`,
        ).toBe(true);
      }
    }
  });

  it("matches function names, argument counts, and ScVal types for all SDK calls (ratcheting known drift)", () => {
    const unexpectedErrors: string[] = [];
    const seenDriftKeys = new Set<string>();

    for (const { contractKey, method, args } of recorded) {
      const key = `${contractKey}.${method}`;
      const errors = validateContractCall(SPECS, contractKey, method, args);
      if (key in KNOWN_ABI_DRIFT) {
        seenDriftKeys.add(key);
        expect(
          errors.some((e) => e.includes(KNOWN_ABI_DRIFT[key])),
          `${key} now matches the contract ABI (or changed drift); remove or update its KNOWN_ABI_DRIFT entry. Got: ${errors.join("; ")}`,
        ).toBe(true);
      } else if (errors.length > 0) {
        unexpectedErrors.push(...errors);
      }
    }

    expect(unexpectedErrors).toEqual([]);
    expect([...seenDriftKeys].sort()).toEqual(
      Object.keys(KNOWN_ABI_DRIFT).sort(),
    );
  });

  it("fails when an SDK call targets an unknown contract function", () => {
    const errors = validateContractCall(SPECS, "invoice", "nonexistent_fn", []);
    expect(errors).toHaveLength(1);
    expect(errors[0]).toContain("unknown contract function");
  });

  it("fails when an SDK call passes the wrong number of arguments", () => {
    const tooFew = validateContractCall(SPECS, "pool", "deposit", [
      new Address(ACCOUNT).toScVal(),
    ]);
    expect(tooFew).toHaveLength(1);
    expect(tooFew[0]).toContain("expected 2 argument(s)");

    const tooMany = validateContractCall(
      SPECS,
      "invoice",
      "get_expiry_window",
      [nativeToScVal(1, { type: "u32" })],
    );
    expect(tooMany).toHaveLength(1);
    expect(tooMany[0]).toContain("expected 0 argument(s)");
  });

  it("fails when an SDK call encodes the wrong ScVal type or BytesN length", () => {
    const wrongType = validateContractCall(SPECS, "pool", "deposit", [
      new Address(ACCOUNT).toScVal(),
      nativeToScVal(100n, { type: "u64" }),
    ]);
    expect(wrongType[0]).toContain("expected u128 (scvU128), got scvU64");

    const wrongBytesLength = validateContractCall(
      SPECS,
      "invoice",
      "submit_attestation",
      [
        xdr.ScVal.scvBytes(Buffer.from(INVOICE_ID_HEX, "hex")),
        xdr.ScVal.scvBytes(Buffer.from([1, 2, 3])),
        xdr.ScVal.scvBytes(Buffer.alloc(64)),
      ],
    );
    expect(wrongBytesLength[0]).toContain(
      "expected BytesN<65> (65 bytes), got 64 bytes",
    );
  });
});
