import React from "react";
import { screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { IndexedDataStatus } from "./IndexedDataStatus";
import { renderWithProviders as render } from "@/test-utils/renderWithProviders";
import { useRecentEvents } from "@/hooks/useEvents";

vi.mock("@/hooks/useEvents", () => ({
  useRecentEvents: vi.fn(),
}));

const refetch = vi.fn().mockResolvedValue(undefined);

function mockLatestEvent(
  event: { ledger: number; ledger_closed_at: number } | undefined,
  error: Error | null = null,
) {
  vi.mocked(useRecentEvents).mockReturnValue({
    events: event ? [event as never] : [],
    isLoading: false,
    error,
    refetch,
  } as never);
}

describe("IndexedDataStatus", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("shows the last indexed ledger as synced when the indexer is current", () => {
    mockLatestEvent({
      ledger: 4242,
      ledger_closed_at: Math.floor(Date.now() / 1000) - 10,
    });
    render(<IndexedDataStatus queryKeys={[["invoices"]]} />);

    const status = screen.getByTestId("stale-data-indicator");
    expect(status).toHaveTextContent("Synced.");
    expect(status).toHaveTextContent("Ledger: 4242");
  });

  it("flags the view as stale when the newest indexed event is too old", () => {
    mockLatestEvent({
      ledger: 100,
      ledger_closed_at: Math.floor(Date.now() / 1000) - 3600,
    });
    render(<IndexedDataStatus queryKeys={[["poolStats"]]} />);

    expect(screen.getByTestId("stale-data-indicator")).toHaveTextContent(
      "Data may be stale.",
    );
  });

  it("flags the view as stale when the indexer status cannot be read", () => {
    mockLatestEvent(undefined, new Error("indexer unavailable"));
    render(<IndexedDataStatus queryKeys={[["poolStats"]]} />);

    expect(screen.getByTestId("stale-data-indicator")).toHaveTextContent(
      "Data may be stale.",
    );
  });

  it("refresh re-reads indexer data without resubmitting anything", async () => {
    mockLatestEvent(undefined);
    render(<IndexedDataStatus queryKeys={[["invoices"], ["poolStats"]]} />);

    fireEvent.click(
      screen.getByRole("button", { name: /manual refresh indexed data/i }),
    );

    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(1));
  });
});
