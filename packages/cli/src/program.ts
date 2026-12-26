import { readFileSync } from "node:fs";
import { Command } from "commander";
import { registerAuthLoginCommand } from "./commands/auth-login.js";
import { registerCheckPoolBalanceCommand } from "./commands/check-pool-balance.js";
import { registerPoolStatsCommand } from "./commands/pool-stats.js";
import { registerInvoiceEventsCommand } from "./commands/invoice-events.js";
import { registerInvoiceExportCommand } from "./commands/invoice-export.js";
import { registerInvoiceGetCommand } from "./commands/invoice-get.js";
import { registerListInvoicesCommand } from "./commands/list-invoices.js";
import { registerLpPositionCommand } from "./commands/lp-position.js";
import { registerWebhookDeliveriesCommand } from "./commands/webhook-deliveries.js";
import { registerCompletionCommand } from "./completion.js";

function readVersion(): string {
  try {
    const pkg = JSON.parse(
      readFileSync(new URL("../package.json", import.meta.url), "utf-8"),
    ) as { version?: string };
    return pkg.version ?? "0.0.0";
  } catch {
    return "0.0.0";
  }
}

/**
 * Builds the command tree. Kept separate from `index.ts` so completion
 * generation and tests can inspect the exact same definitions the binary runs.
 */
export function createProgram(): Command {
  const program = new Command();

  program
    .name("trusttrove")
    .description(
      "CLI for interacting with TrusTrove Soroban contracts on Stellar",
    )
    .version(readVersion(), "-v, --version", "output the current version");

  registerCheckPoolBalanceCommand(program);
  registerPoolStatsCommand(program);
  registerListInvoicesCommand(program);
  registerLpPositionCommand(program);
  registerAuthLoginCommand(program);
  registerInvoiceExportCommand(program);
  registerInvoiceGetCommand(program);
  registerInvoiceEventsCommand(program);
  registerWebhookDeliveriesCommand(program);
  registerCompletionCommand(program);

  return program;
}
