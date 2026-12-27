import type { Command } from "commander";

/**
 * Returns the program's existing `<name>` subcommand, creating it (with the
 * given description) when no command with that name is registered yet.
 *
 * Commands that share a parent group — `invoice export`, `invoice get`,
 * `invoice events`, `auth login` — must all attach their subcommands to the
 * same Commander node. Calling `program.command("invoice")` twice would build
 * two sibling commands with the same name, and only the first would ever
 * match during parsing. Routing every registrar through this helper keeps a
 * single parent regardless of registration order, so tests and `program.ts`
 * can register subcommands independently.
 */
export function getOrCreateCommandGroup(
  program: Command,
  name: string,
  description: string,
): Command {
  const existing = program.commands.find((command) => command.name() === name);
  if (existing) return existing;
  return program.command(name).description(description);
}
