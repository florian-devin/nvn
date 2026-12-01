import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { useResizable, useStoredSize, ResizeHandle } from "./Resize";
import { Drawer } from "./Display";

// jsdom has no PointerEvent: pointer events would lose their coordinates.
if (!("PointerEvent" in globalThis)) {
  class PointerEventPolyfill extends MouseEvent {
    pointerId: number;
    constructor(type: string, init: PointerEventInit = {}) {
      super(type, init);
      this.pointerId = init.pointerId ?? 0;
    }
  }
  (globalThis as unknown as { PointerEvent: typeof MouseEvent }).PointerEvent = PointerEventPolyfill;
}

const bounds = { min: 100, max: 500, initial: 200 };

function Panel({ side = "left" as "left" | "right" }) {
  const [w, setW] = useStoredSize("test", bounds);
  return (
    <div>
      <output data-testid="w">{w}</output>
      <ResizeHandle label="Resize" side={side} value={w} bounds={bounds} onChange={setW} />
    </div>
  );
}

afterEach(() => localStorage.clear());

// Covers: REQ-UI-011
describe("ResizeHandle", () => {
  it("resizes with the mouse, clamps, remembers and resets", () => {
    const { unmount } = render(<Panel />);
    const h = screen.getByRole("separator", { name: "Resize" });
    const w = () => Number(screen.getByTestId("w").textContent);
    // A handle on the left edge: dragging left enlarges the panel.
    fireEvent.pointerDown(h, { button: 0, clientX: 500, pointerId: 1 });
    fireEvent.pointerMove(h, { clientX: 440, pointerId: 1 });
    fireEvent.pointerUp(h, { pointerId: 1 });
    expect(w()).toBe(260);
    fireEvent.pointerDown(h, { button: 0, clientX: 500, pointerId: 1 });
    fireEvent.pointerMove(h, { clientX: 2000, pointerId: 1 });
    fireEvent.pointerUp(h, { pointerId: 1 });
    expect(w()).toBe(100); // clamped to the minimum
    expect(h.getAttribute("aria-valuenow")).toBe("100");
    unmount();
    render(<Panel />);
    expect(w()).toBe(100); // remembered
    fireEvent.doubleClick(screen.getByRole("separator"));
    expect(w()).toBe(200);
  });

  it("resizes with the keyboard", () => {
    render(<Panel side="right" />);
    const h = screen.getByRole("separator");
    const w = () => Number(screen.getByTestId("w").textContent);
    fireEvent.keyDown(h, { key: "ArrowRight" });
    expect(w()).toBe(216);
    fireEvent.keyDown(h, { key: "ArrowLeft", shiftKey: true });
    expect(w()).toBe(152);
    fireEvent.keyDown(h, { key: "End" });
    expect(w()).toBe(500);
  });
});

function Sized({ room }: { room: number }) {
  const r = useResizable("sized", bounds, "--w", "left", "Resize", () => room);
  return (
    <aside {...r.props} data-testid="panel">
      {r.handle}
    </aside>
  );
}

// Covers: REQ-UI-011
describe("useResizable", () => {
  it("shows a remembered width within the room left, without forgetting it", () => {
    localStorage.setItem("nvn.size.sized", "450");
    const { unmount } = render(<Sized room={300} />);
    const panel = screen.getByTestId("panel");
    expect(panel.style.getPropertyValue("--w")).toBe("300px");
    expect(screen.getByRole("separator").getAttribute("aria-valuenow")).toBe("300");
    expect(panel.hasAttribute("data-resizable")).toBe(true);
    // A drag cannot go past the room either.
    const h = screen.getByRole("separator");
    fireEvent.pointerDown(h, { button: 0, clientX: 500, pointerId: 1 });
    fireEvent.pointerMove(h, { clientX: 100, pointerId: 1 });
    fireEvent.pointerUp(h, { pointerId: 1 });
    expect(panel.style.getPropertyValue("--w")).toBe("300px");
    unmount();
    localStorage.setItem("nvn.size.sized", "450");
    render(<Sized room={1000} />);
    expect(screen.getByTestId("panel").style.getPropertyValue("--w")).toBe("450px");
  });
});

// Covers: REQ-UI-011
describe("Drawer", () => {
  it("opens at its remembered width, resizes from its left edge and still closes with Esc", () => {
    localStorage.setItem("nvn.size.diagnostics", "700");
    const onClose = vi.fn();
    render(
      <Drawer title="Diagnostics of A" sizeKey="diagnostics" onClose={onClose}>
        <p>rows</p>
      </Drawer>,
    );
    const dialog = screen.getByRole("dialog", { name: "Diagnostics of A" });
    expect(dialog.style.width).toBe("700px");
    const h = screen.getByRole("separator");
    fireEvent.pointerDown(h, { button: 0, clientX: 300, pointerId: 1 });
    fireEvent.pointerMove(h, { clientX: 200, pointerId: 1 });
    fireEvent.pointerUp(h, { pointerId: 1 });
    expect(dialog.style.width).toBe("800px");
    expect(localStorage.getItem("nvn.size.diagnostics")).toBe("800");
    fireEvent.keyDown(dialog, { key: "Escape" });
    expect(onClose).toHaveBeenCalled();
  });
});
