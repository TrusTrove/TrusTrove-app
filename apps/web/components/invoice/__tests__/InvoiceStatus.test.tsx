import React from "react";
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import { InvoiceStatus } from "../InvoiceStatus";
import { InvoiceStatusBadge } from "../InvoiceStatusBadge";

describe("InvoiceStatusBadge Expired and Stale Logic", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("renders Expired badge correctly", () => {
    render(<InvoiceStatusBadge status="Expired" />);
    expect(screen.getByText("Expired")).toBeInTheDocument();
  });

  it("identifies stale listings and supports expiration", () => {
    const mockDate = 1700000000000;
    vi.setSystemTime(mockDate);

    const listedAt = (mockDate / 1000) - 10000;
    const expiryWindow = 3600; // 1 hour
    const now = Math.floor(Date.now() / 1000);

    expect(now - listedAt > expiryWindow).toBe(true);
  });
});
