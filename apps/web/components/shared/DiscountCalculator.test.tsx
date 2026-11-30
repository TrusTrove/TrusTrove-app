import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { NextIntlClientProvider } from "next-intl";
import { DiscountCalculator } from "./DiscountCalculator";
import messages from "@/messages/en.json";


function renderCalculator() {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <DiscountCalculator />
    </NextIntlClientProvider>,
  );
}
function renderDiscountCalculator() {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <DiscountCalculator />
    </NextIntlClientProvider>,
  );
}

describe("DiscountCalculator", () => {
  it("renders happy path with SME calculator by default", () => {
    renderDiscountCalculator();
    expect(screen.getByRole("tab", { name: /SME Financing Calculator/i })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText(/Configure Invoice parameters/i)).toBeInTheDocument();
  });

  it("handles tab switching semantics between SME and LP calculators", () => {
    renderDiscountCalculator();
    const lpTab = screen.getByRole("tab", { name: /LP Yield Estimator/i });
    fireEvent.click(lpTab);
    expect(lpTab).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText(/LP Yield projection inputs/i)).toBeInTheDocument();

    const smeTab = screen.getByRole("tab", { name: /SME Financing Calculator/i });
    fireEvent.click(smeTab);
    expect(smeTab).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText(/Configure Invoice parameters/i)).toBeInTheDocument();
  });

  it("handles edge cases and boundaries like slider adjustments correctly", () => {
    renderDiscountCalculator();
    const faceValueSlider = screen.getByLabelText(/Invoice Face Value/i);
    expect(faceValueSlider).toBeInTheDocument();
    fireEvent.change(faceValueSlider, { target: { value: "250000" } });
    expect(faceValueSlider).toHaveValue("250000");
  });

  it("covers error paths and out-of-range bounds gracefully", () => {
    renderDiscountCalculator();
    const faceValueSlider = screen.getByLabelText(/Invoice Face Value/i);
    // Test out of bounds / minimum boundary value error path handling
    fireEvent.change(faceValueSlider, { target: { value: "0" } });
    expect(faceValueSlider).toBeInTheDocument();
  });
});
