const INVOICE_ID_PATTERN = /^[0-9a-fA-F]{64}$/;

/**
 * Returns `true` when `id` is a valid 64-character hexadecimal invoice ID.
 */
export function isValidInvoiceId(id: string): boolean {
  return INVOICE_ID_PATTERN.test(id);
}
