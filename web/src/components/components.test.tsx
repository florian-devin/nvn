import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { Button } from "./Button";
import { Dialog } from "./Dialog";
import { StepNav } from "./StepNav";
import { SideBadge } from "./SideBadge";

describe("StepNav", () => {
  it("marks the active step and disables unreachable ones", () => {
    render(
      <StepNav
        steps={[
          { label: "Load & configure", state: "active" },
          { label: "Results", state: "disabled", reason: "Run a comparison first" },
        ]}
      />,
    );
    expect(screen.getByText("Load & configure").closest("[aria-current]")).toHaveAttribute(
      "aria-current",
      "step",
    );
    const results = screen.getByText("Results").closest("[aria-disabled]");
    expect(results).toHaveAttribute("title", "Run a comparison first");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("makes done steps clickable", () => {
    const onSelect = vi.fn();
    render(<StepNav steps={[{ label: "Load & configure", state: "done", onSelect }]} />);
    fireEvent.click(screen.getByRole("button", { name: /Load & configure/ }));
    expect(onSelect).toHaveBeenCalledOnce();
  });
});

describe("Button", () => {
  it("defaults to a non-submitting button", () => {
    render(<Button>Go</Button>);
    expect(screen.getByRole("button", { name: "Go" })).toHaveAttribute("type", "button");
  });

  it("requires an aria-label for icon buttons (REQ-UI-002)", () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    expect(() => render(<Button variant="icon">x</Button>)).toThrow(/aria-label/);
  });
});

describe("Dialog", () => {
  it("is labelled, focuses its first control and closes on Escape", () => {
    const onClose = vi.fn();
    render(
      <Dialog title="Settings" closeLabel="Close settings" onClose={onClose}>
        <button type="button">Inside</button>
      </Dialog>,
    );
    const dialog = screen.getByRole("dialog", { name: "Settings" });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Close settings" }));
    fireEvent.keyDown(dialog, { key: "Escape" });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("traps focus with Tab", () => {
    render(
      <Dialog title="T" closeLabel="Close" onClose={() => {}}>
        <button type="button">Last</button>
      </Dialog>,
    );
    const last = screen.getByRole("button", { name: "Last" });
    last.focus();
    fireEvent.keyDown(last, { key: "Tab" });
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Close" }));
  });
});

describe("SideBadge", () => {
  it("shows the letter, not only a colour (REQ-UI-003)", () => {
    render(<SideBadge side="B" />);
    expect(screen.getByLabelText("Side B")).toHaveTextContent("B");
  });
});
