import { describe, expect, it } from "vitest";
import { format } from "date-fns";
import {
  getDueDateBounds,
  parseLocalDueDate,
  toDueDateTimestamp,
} from "./InvoiceForm";

describe("InvoiceForm due date timezone handling (#1472)", () => {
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

  it("sends the end of the picked local day so the displayed date never shifts", () => {
    // In UTC-5 `new Date("2027-06-15")` would be 2027-06-14 19:00 local time.
    const picked = "2027-06-15";
    const timestamp = toDueDateTimestamp(picked);
    const displayed = new Date(timestamp * 1000);

    expect(format(displayed, "yyyy-MM-dd")).toBe(picked);
    expect(displayed.getHours()).toBe(23);
    expect(displayed.getMinutes()).toBe(59);
    expect(displayed.getSeconds()).toBe(59);
  });

  it("builds local-midnight bounds from the contract lifetime", () => {
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    const { minDate, maxDate } = getDueDateBounds(today, 500);

    const expectedMin = new Date(today);
    expectedMin.setDate(expectedMin.getDate() + 7);
    const expectedMax = new Date(today);
    expectedMax.setDate(expectedMax.getDate() + 500);
    expect(minDate.getTime()).toBe(expectedMin.getTime());
    expect(maxDate.getTime()).toBe(expectedMax.getTime());
    expect(parseLocalDueDate(format(minDate, "yyyy-MM-dd"))).toEqual(minDate);
    expect(parseLocalDueDate(format(maxDate, "yyyy-MM-dd"))).toEqual(maxDate);
  });
});
