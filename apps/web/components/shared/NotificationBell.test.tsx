import { useState } from "react";
import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { NotificationBell } from "./NotificationBell";
import messages from "@/messages/en.json";
import type { NotificationEvent } from "@/types/notifications";

function renderBell(
  notifications: NotificationEvent[] = [],
  onOpen?: () => void,
) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <NotificationBell notifications={notifications} onOpen={onOpen} />
    </NextIntlClientProvider>,
  );
}

function makeNotif(
  id: string,
  read: boolean,
  overrides: Partial<NotificationEvent> = {},
): NotificationEvent {
  return {
    id,
    type: "Invoice Created",
    invoiceId: `inv-${id}`,
    message: `Message ${id}`,
    timestamp: Date.now() / 1000 - 120,
    read,
    ...overrides,
  };
}

describe("NotificationBell", () => {
  it("renders empty state", () => {
    renderBell([]);
    const button = screen.getByRole("button", { name: /^Notifications$/i });
    expect(button).toBeDefined();

    fireEvent.click(button);
    expect(screen.getByText("No notifications yet")).toBeDefined();
  });

  it("renders unread count and items", () => {
    const mockNotifs = [makeNotif("1", false, { message: "New invoice" })];

    renderBell(mockNotifs);

    const button = screen.getByRole("button", {
      name: "Notifications, 1 unread",
    });
    fireEvent.click(button);

    expect(screen.getByText("1 new")).toBeDefined();
    expect(screen.getByText("Invoice Created")).toBeDefined();
    expect(screen.getByText("New invoice")).toBeDefined();
    expect(screen.getByText(/m ago/)).toBeDefined();
  });

  it("calls onOpen when opened", () => {
    const onOpen = vi.fn();
    renderBell([], onOpen);

    const button = screen.getByRole("button", { name: "Notifications" });
    fireEvent.click(button);

    expect(onOpen).toHaveBeenCalledTimes(1);
  });

  it("filters notifications by activity category without changing read status", () => {
    const notifs = [
      makeNotif("1", false, {
        type: "Invoice Funded",
        message: "INV#1 funded",
      }),
      makeNotif("2", true, {
        type: "Delivery Confirmed",
        message: "INV#2 confirmed",
      }),
    ];
    renderBell(notifs);

    fireEvent.click(screen.getByRole("button", { name: /notifications/i }));
    expect(screen.getByText("INV#1 funded")).toBeDefined();
    expect(screen.getByText("INV#2 confirmed")).toBeDefined();
    expect(screen.getByRole("tab", { name: "All (2)" })).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: "Delivery (1)" }));
    expect(screen.queryByText("INV#1 funded")).toBeNull();
    expect(screen.getByText("INV#2 confirmed")).toBeDefined();

    fireEvent.click(screen.getByRole("tab", { name: "Funding (1)" }));
    expect(screen.getByText("INV#1 funded")).toBeDefined();
    expect(screen.queryByText("INV#2 confirmed")).toBeNull();

    // Filtering is view-only: the unread count is unchanged.
    expect(
      screen.getByRole("button", { name: "Notifications, 1 unread" }),
    ).toBeDefined();
    expect(notifs[0].read).toBe(false);
  });

  it("shows an empty state for a category with no activity", () => {
    renderBell([makeNotif("1", false, { type: "Invoice Funded" })]);

    fireEvent.click(screen.getByRole("button", { name: /notifications/i }));
    fireEvent.click(screen.getByRole("tab", { name: "Delivery (0)" }));

    expect(screen.getByText("No matching activity")).toBeDefined();
  });

  it("exposes unread count in the button aria-label for 0, 1, and multiple unread items", () => {
    const { rerender } = renderBell([makeNotif("1", true)]);
    expect(screen.getByRole("button", { name: "Notifications" })).toBeDefined();

    rerender(
      <NextIntlClientProvider locale="en" messages={messages}>
        <NotificationBell notifications={[makeNotif("1", false)]} />
      </NextIntlClientProvider>,
    );
    expect(
      screen.getByRole("button", { name: "Notifications, 1 unread" }),
    ).toBeDefined();

    rerender(
      <NextIntlClientProvider locale="en" messages={messages}>
        <NotificationBell
          notifications={[
            makeNotif("1", false),
            makeNotif("2", false),
            makeNotif("3", false),
            makeNotif("4", true),
          ]}
        />
      </NextIntlClientProvider>,
    );
    expect(
      screen.getByRole("button", { name: "Notifications, 3 unread" }),
    ).toBeDefined();
  });

  it("marks the unread indicator dot as aria-hidden", () => {
    renderBell([makeNotif("1", false)]);
    const button = screen.getByRole("button", {
      name: "Notifications, 1 unread",
    });
    const dot = button.querySelector("span[aria-hidden='true']");
    expect(dot).not.toBeNull();
  });

  it("sets aria-haspopup, aria-expanded, and aria-controls on the trigger and dialog semantics on the panel", () => {
    renderBell([makeNotif("1", false)]);
    const button = screen.getByRole("button", {
      name: "Notifications, 1 unread",
    });

    expect(button.getAttribute("aria-haspopup")).toBe("dialog");
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(button.getAttribute("aria-controls")).toBeNull();

    fireEvent.click(button);

    const dialog = screen.getByRole("dialog", { name: "Notifications" });
    expect(dialog).toBeDefined();
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    expect(button.getAttribute("aria-expanded")).toBe("true");
    expect(button.getAttribute("aria-controls")).toBe(
      dialog.getAttribute("id"),
    );
  });

  it("renders notifications as a list with visually hidden Unread text only on unread items", () => {
    renderBell([
      makeNotif("1", false, { message: "First unread" }),
      makeNotif("2", true, { message: "Second read" }),
    ]);

    fireEvent.click(
      screen.getByRole("button", { name: "Notifications, 1 unread" }),
    );

    const list = screen.getByRole("list");
    const items = within(list).getAllByRole("listitem");
    expect(items).toHaveLength(2);

    expect(within(items[0]).getByText("Unread")).toBeDefined();
    expect(within(items[1]).queryByText("Unread")).toBeNull();
  });

  it("anchors left and uses a viewport-capped width when align='left'", () => {
    const { container } = render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <NotificationBell notifications={[]} align="left" />
      </NextIntlClientProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: /notifications/i }));

    const panel = container.querySelector("div.absolute");
    expect(panel).not.toBeNull();
    expect(panel?.className).toContain("left-0");
    expect(panel?.className).toContain("right-auto");
    expect(panel?.className).toContain("w-[min(20rem,calc(100vw-2rem))]");
    expect(panel?.className).not.toContain("md:right-auto");
    expect(panel?.className).not.toContain("md:left-auto");
  });

  it("keeps the 'N new' badge when opening marks everything read (#1176)", () => {
    // Mirrors the app wiring: onOpen is markAllAsRead, which flips every
    // notification to read in the same click that opens the dropdown.
    function Harness() {
      const [notifs, setNotifs] = useState([
        makeNotif("1", false),
        makeNotif("2", false),
        makeNotif("3", true),
      ]);
      return (
        <NextIntlClientProvider locale="en" messages={messages}>
          <NotificationBell
            notifications={notifs}
            onOpen={() =>
              setNotifs((prev) => prev.map((n) => ({ ...n, read: true })))
            }
          />
        </NextIntlClientProvider>
      );
    }
    render(<Harness />);

    fireEvent.click(
      screen.getByRole("button", { name: "Notifications, 2 unread" }),
    );

    // The badge shows the count captured on open, while the bell itself
    // reflects that everything is now read.
    expect(screen.getByText("2 new")).toBeDefined();
    const bellButton = screen.getByRole("button", { name: "Notifications" });

    // Closing and reopening with nothing unread shows no badge.
    fireEvent.click(bellButton);
    fireEvent.click(bellButton);
    expect(screen.queryByText(/\d+ new/)).toBeNull();
  });
});
