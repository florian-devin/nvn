import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ParametersBox } from "./ParametersBox";

// Covers: REQ-IN-013
describe("ParametersBox", () => {
  it("applies the text with the button or Ctrl+Enter, and cancels a draft", () => {
    const onApply = vi.fn();
    const { rerender } = render(
      <ParametersBox label="Parameters of A" hint="hint" value="" onApply={onApply} />,
    );
    const box = screen.getByRole("textbox", { name: "Parameters of A" });
    expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
    fireEvent.change(box, { target: { value: "number = 1" } });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    expect(onApply).toHaveBeenLastCalledWith("number = 1");
    fireEvent.change(box, { target: { value: "number = 2" } });
    fireEvent.keyDown(box, { key: "Enter", ctrlKey: true });
    expect(onApply).toHaveBeenLastCalledWith("number = 2");
    // The applied value comes back from the server: no pending change.
    rerender(<ParametersBox label="Parameters of A" hint="hint" value="number = 2" onApply={onApply} />);
    expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
    fireEvent.change(box, { target: { value: "number = 3" } });
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect((box as HTMLTextAreaElement).value).toBe("number = 2");
  });
});
