import { describe, expect, it } from "vitest";
import { format } from "date-fns";
import { parseLocalDueDate, toDueDateTimestamp } from "./InvoiceForm";

describe("InvoiceForm due date timezone handling", () => {
  it("parses yyyy-MM-dd as local midnight matching the picked calendar day", () => {
    const picked = "2027-06-15";
    const parsed = parseLocalDueDate(picked);

    expect(parsed.getFullYear()).toBe(2027);
    expect(parsed.getMonth()).toBe(5);
    expect(parsed.getDate()).toBe(15);
    expect(parsed.getHours()).toBe(0);
    expect(parsed.getMinutes()).toBe(0);
    expect(parsed.getSeconds()).toBe(0);
    expect(format(parsed, "yyyy-MM-dd")).toBe(picked);
  });

  it("converts yyyy-MM-dd to end of the picked local day so display matches the picked day", () => {
    const picked = "2027-06-15";
    const ts = toDueDateTimestamp(picked);
    const displayed = new Date(ts * 1000);

    expect(format(displayed, "yyyy-MM-dd")).toBe(picked);
    expect(displayed.getHours()).toBe(23);
    expect(displayed.getMinutes()).toBe(59);
    expect(displayed.getSeconds()).toBe(59);
  });

  it("treats exactly 7 local calendar days from local midnight as valid", () => {
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    const minDate = new Date(today);
    minDate.setDate(minDate.getDate() + 7);
    const sevenDaysStr = format(minDate, "yyyy-MM-dd");

    const selected = parseLocalDueDate(sevenDaysStr);
    expect(selected.getTime()).toBe(minDate.getTime());
    expect(selected.getTime() < minDate.getTime()).toBe(false);
  });
});
