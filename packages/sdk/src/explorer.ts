export type ExplorerNetwork = "mainnet" | "testnet" | "futurenet" | "pubnet";

export type ExplorerItemType = "transaction" | "account" | "contract";

const EXPLORER_NETWORKS: Record<ExplorerNetwork, string> = {
  mainnet: "public",
  pubnet: "public",
  testnet: "testnet",
  futurenet: "futurenet",
};

/**
 * Generates a Stellar Expert explorer URL for a given network, item type, and identifier.
 * Rejects unsupported network names and safely encodes identifiers.
 */

export function getExplorerUrl(
  network: string,
  type: ExplorerItemType,
  id: string,
): string {
  if (!network || typeof network !== "string") {
    throw new Error(
      `Invalid network "${network}". Expected one of: mainnet, testnet, futurenet, pubnet.`,
    );
  }

  const normalizedNetwork = network.trim().toLowerCase() as ExplorerNetwork;
  const netParam = EXPLORER_NETWORKS[normalizedNetwork];
  if (!netParam) {
    throw new Error(
      `Unsupported network name "${network}". Expected one of: mainnet, testnet, futurenet, pubnet.`,
    );
  }

  if (!id || typeof id !== "string" || id.trim() === "") {
    throw new Error(`Invalid identifier "${id}". Identifier cannot be empty.`);
  }

  const trimmedId = id.trim();
  const encodedId = encodeURIComponent(trimmedId);

  let pathSegment: string;
  switch (type) {
    case "transaction":
      pathSegment = "tx";
      break;
    case "account":
      pathSegment = "account";
      break;
    case "contract":
      pathSegment = "contract";
      break;
    default:
      throw new Error(`Unsupported explorer item type "${String(type)}".`);
  }

  return `https://stellar.expert/explorer/${netParam}/${pathSegment}/${encodedId}`;
}
