#!/usr/bin/env node
/**
 * Refreshes the vendored Soroban contract ABI snapshot used by
 * `packages/sdk/src/clients/contractAbi.test.ts` to verify that every SDK
 * `writeContract` / `readContract` call matches the on-chain contract ABI.
 *
 * Supported sources:
 *   1. `--bindings-dir <path/to/TrusTrove-contract/bindings/ts>`
 *      Parses generated TypeScript contract bindings (and sibling `contracts/`
 *      Rust signatures when present to preserve `Symbol` vs `String`).
 *   2. `--wasm-dir <path/to/target/wasm32v1-none/release>`
 *      Runs `stellar contract inspect --wasm <file> --output json-formatted`.
 *
 * Pass `--check` to exit non-zero if the committed snapshot differs.
 */
import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = dirname(fileURLToPath(import.meta.url));
const DEFAULT_OUT = resolve(
  __dirname,
  "../src/clients/__fixtures__/contract-specs.json",
);

const TRUSTROVE_CONTRACTS = [
  { key: "registry", pascal: "Registry", wasm: "trusttrove_registry.wasm" },
  { key: "invoice", pascal: "Invoice", wasm: "trusttrove_invoice.wasm" },
  { key: "escrow", pascal: "Escrow", wasm: "trusttrove_escrow.wasm" },
  { key: "pool", pascal: "Pool", wasm: "trusttrove_pool.wasm" },
];

/** External / standard contracts wrapped by SDK clients (`TokenClient`, `AgentRegistryClient`). */
const EXTERNAL_SPECS = {
  token: {
    source: "SEP-41 Stellar Asset Contract standard interface",
    unions: {},
    structs: {},
    functions: {
      allowance: [
        { name: "from", type: "Address" },
        { name: "spender", type: "Address" },
      ],
      approve: [
        { name: "from", type: "Address" },
        { name: "spender", type: "Address" },
        { name: "amount", type: "i128" },
        { name: "expiration_ledger", type: "u32" },
      ],
    },
  },
  agent_registry: {
    source: "Underwrite external agent-registry contract",
    unions: {},
    structs: {},
    functions: {
      get_agent: [{ name: "agent_id", type: "Symbol" }],
    },
  },
};

function splitTopLevel(input, delimiter = ";") {
  const parts = [];
  let depth = 0;
  let current = "";
  for (const ch of input) {
    if ("(<[{".includes(ch)) depth += 1;
    else if (")>]}".includes(ch)) depth -= 1;
    if (ch === delimiter && depth === 0) {
      if (current.trim()) parts.push(current.trim());
      current = "";
    } else {
      current += ch;
    }
  }
  if (current.trim()) parts.push(current.trim());
  return parts;
}

function normalizeTsType(tsType, rustParamType) {
  const clean = tsType.replace(/\s+/g, " ").trim();
  if (clean === "string") {
    return rustParamType && /\bSymbol\b/.test(rustParamType)
      ? "Symbol"
      : "String";
  }
  if (clean === "boolean") return "bool";
  if (clean.startsWith("Option<") && clean.endsWith(">")) {
    const inner = clean.slice(7, -1);
    return `Option<${normalizeTsType(inner, rustParamType)}>`;
  }
  if (clean.startsWith("Array<") && clean.endsWith(">")) {
    const inner = clean.slice(6, -1);
    return `Vec<${normalizeTsType(inner, rustParamType)}>`;
  }
  if (clean.startsWith("Map<") && clean.endsWith(">")) {
    const [k, v] = splitTopLevel(clean.slice(4, -1), ",");
    return `Map<${normalizeTsType(k)}, ${normalizeTsType(v)}>`;
  }
  if (clean.startsWith("readonly [") && clean.endsWith("]")) {
    const items = splitTopLevel(clean.slice(10, -1), ",");
    return `Tuple<${items.map((x) => normalizeTsType(x)).join(", ")}>`;
  }
  return clean;
}

function readRustSymbolParams(contractsRoot, key) {
  const srcDir = resolve(contractsRoot, key, "src");
  if (!existsSync(srcDir)) return new Map();
  const rustFiles = readdirSync(srcDir).filter((f) => f.endsWith(".rs"));
  const combined = rustFiles
    .map((f) => readFileSync(resolve(srcDir, f), "utf8"))
    .join("\n");
  const fnParamMap = new Map();
  const fnRe = /pub\s+fn\s+([a-zA-Z0-9_]+)\s*\(([\s\S]*?)\)\s*(?:->|\{)/g;
  let match;
  while ((match = fnRe.exec(combined)) !== null) {
    const [, fnName, rawParams] = match;
    const pMap = new Map();
    for (const part of splitTopLevel(rawParams, ",")) {
      const idx = part.indexOf(":");
      if (idx === -1) continue;
      const pName = part.slice(0, idx).trim();
      const pType = part.slice(idx + 1).trim();
      if (pName !== "env" && pName !== "&self") pMap.set(pName, pType);
    }
    fnParamMap.set(fnName, pMap);
  }
  return fnParamMap;
}

function parseTsBinding(tsSource, pascalName, rustFnMap) {
  const unions = {};
  const unionRe = /export type (\w+)\s*=((?:\r?\n\s*\|\s*\{[^\r\n]+\})+);/g;
  let m;
  while ((m = unionRe.exec(tsSource)) !== null) {
    const [, uName, body] = m;
    const tags = Array.from(
      body.matchAll(/\{\s*tag:\s*"([^"]+)"/g),
      (x) => x[1],
    );
    if (tags.length > 0) unions[uName] = tags;
  }

  const structs = {};
  const structRe = /export interface (\w+)\s*\{([\s\S]*?)\}/g;
  while ((m = structRe.exec(tsSource)) !== null) {
    const [, sName, body] = m;
    if (sName === `${pascalName}Client`) continue;
    const fields = {};
    for (const line of body.split(/\r?\n/)) {
      const fm = line.trim().match(/^(\w+):\s*(.+);$/);
      if (fm) fields[fm[1]] = normalizeTsType(fm[2]);
    }
    structs[sName] = fields;
  }

  const ifaceRe = new RegExp(
    `export interface ${pascalName}Client\\s*\\{([\\s\\S]*?)\\n\\}`,
  );
  const ifaceMatch = tsSource.match(ifaceRe);
  if (!ifaceMatch) {
    throw new Error(`Could not find ${pascalName}Client interface`);
  }
  const functions = {};
  for (const rawLine of ifaceMatch[1].split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    const noArg = line.match(/^(\w+)\(\):\s*Promise<.+>;$/);
    if (noArg) {
      functions[noArg[1]] = [];
      continue;
    }
    const withArgs = line.match(
      /^(\w+)\(args:\s*\{\s*(.+?)\s*\}\):\s*Promise<.+>;$/,
    );
    if (withArgs) {
      const [, fnName, argsBody] = withArgs;
      const rustParams = rustFnMap.get(fnName) ?? new Map();
      functions[fnName] = splitTopLevel(argsBody, ";").map((entry) => {
        const idx = entry.indexOf(":");
        const pName = entry.slice(0, idx).trim();
        const pType = entry.slice(idx + 1).trim();
        return {
          name: pName,
          type: normalizeTsType(pType, rustParams.get(pName)),
        };
      });
    }
  }
  return { unions, structs, functions };
}

const INSPECT_PRIMITIVES = {
  bool: "bool",
  void: "void",
  u32: "u32",
  i32: "i32",
  u64: "u64",
  i64: "i64",
  timepoint: "u64",
  duration: "u64",
  u128: "u128",
  i128: "i128",
  u256: "u256",
  i256: "i256",
  bytes: "Bytes",
  string: "String",
  symbol: "Symbol",
  address: "Address",
  muxed_address: "Address",
};

function inspectTypeToCanonical(typeDef) {
  if (typeof typeDef === "string")
    return INSPECT_PRIMITIVES[typeDef] ?? typeDef;
  if (!typeDef || typeof typeDef !== "object") return "unknown";
  if ("option" in typeDef)
    return `Option<${inspectTypeToCanonical(typeDef.option.value_type)}>`;
  if ("vec" in typeDef)
    return `Vec<${inspectTypeToCanonical(typeDef.vec.element_type)}>`;
  if ("map" in typeDef) {
    const k = inspectTypeToCanonical(typeDef.map.key_type);
    const v = inspectTypeToCanonical(typeDef.map.value_type);
    return `Map<${k}, ${v}>`;
  }
  if ("bytes_n" in typeDef) return `BytesN<${typeDef.bytes_n.n}>`;
  if ("udt" in typeDef) return typeDef.udt.name;
  if ("tuple" in typeDef) {
    const els = typeDef.tuple.value_types.map(inspectTypeToCanonical);
    return `Tuple<${els.join(", ")}>`;
  }
  return "unknown";
}

function parseStellarInspectEntries(entries) {
  const unions = {};
  const structs = {};
  const functions = {};
  for (const entry of entries) {
    if (entry.function_v0) {
      const fn = entry.function_v0;
      functions[fn.name] = (fn.inputs ?? []).map((inp) => ({
        name: inp.name,
        type: inspectTypeToCanonical(inp.type_),
      }));
    } else if (entry.udt_union_v0) {
      const u = entry.udt_union_v0;
      unions[u.name] = (u.cases ?? []).map(
        (c) => c.void_v0?.name ?? c.tuple_v0?.name ?? "",
      );
    } else if (entry.udt_struct_v0) {
      const s = entry.udt_struct_v0;
      const fields = {};
      for (const f of s.fields ?? []) {
        fields[f.name] = inspectTypeToCanonical(f.type_);
      }
      structs[s.name] = fields;
    }
  }
  return { unions, structs, functions };
}

function parseArgs(argv) {
  const out = {
    bindingsDir: null,
    wasmDir: null,
    outFile: DEFAULT_OUT,
    check: false,
  };
  for (let i = 0; i < argv.length; i += 1) {
    if (argv[i] === "--bindings-dir") out.bindingsDir = resolve(argv[++i]);
    else if (argv[i] === "--wasm-dir") out.wasmDir = resolve(argv[++i]);
    else if (argv[i] === "--out") out.outFile = resolve(argv[++i]);
    else if (argv[i] === "--check") out.check = true;
  }
  return out;
}

function buildSnapshot({ bindingsDir, wasmDir }) {
  if (!bindingsDir && !wasmDir) {
    throw new Error(
      "Usage: node scripts/refresh-contract-specs.mjs (--bindings-dir <TrusTrove-contract/bindings/ts> | --wasm-dir <wasm-dir>) [--out <file>] [--check]",
    );
  }
  const contracts = {};
  const contractsRoot = bindingsDir
    ? resolve(bindingsDir, "../../contracts")
    : null;

  for (const { key, pascal, wasm } of TRUSTROVE_CONTRACTS) {
    if (bindingsDir) {
      const tsPath = resolve(bindingsDir, `${key}.ts`);
      const tsSource = readFileSync(tsPath, "utf8");
      const rustFnMap = contractsRoot
        ? readRustSymbolParams(contractsRoot, key)
        : new Map();
      contracts[key] = {
        source: `TrusTrove-contract/bindings/ts/${key}.ts`,
        ...parseTsBinding(tsSource, pascal, rustFnMap),
      };
    } else {
      const wasmPath = resolve(wasmDir, wasm);
      const stdout = execFileSync(
        "stellar",
        [
          "contract",
          "inspect",
          "--wasm",
          wasmPath,
          "--output",
          "json-formatted",
        ],
        { encoding: "utf8" },
      );
      contracts[key] = {
        source: `stellar contract inspect (${wasm})`,
        ...parseStellarInspectEntries(JSON.parse(stdout)),
      };
    }
  }
  Object.assign(contracts, EXTERNAL_SPECS);
  return `${JSON.stringify({ schemaVersion: 1, contracts }, null, 2)}\n`;
}

const opts = parseArgs(process.argv.slice(2));
const rendered = buildSnapshot(opts);

if (opts.check) {
  const existing = existsSync(opts.outFile)
    ? readFileSync(opts.outFile, "utf8")
    : "";
  if (existing !== rendered) {
    console.error(`Contract spec snapshot is stale: ${opts.outFile}`);
    process.exit(1);
  }
  console.log(`Contract spec snapshot is up to date: ${opts.outFile}`);
} else {
  writeFileSync(opts.outFile, rendered, "utf8");
  console.log(`Wrote contract spec snapshot to ${opts.outFile}`);
}
