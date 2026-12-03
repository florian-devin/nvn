import { describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { ParamChip, SegmentedControl, Switch, UnitInput } from "./Controls";
import { DeltaBadge, FacetGroup, StatusBadge, SummaryPill, Tabs } from "./Display";
import { QueryBox } from "./QueryBox";

describe("badges (REQ-UI-003)", () => {
  it("gives every status a text badge with its own class", () => {
    const { container } = render(
      <>
        <StatusBadge status="mismatch" />
        <StatusBadge status="conn" />
        <StatusBadge status="a-only" />
        <StatusBadge status="b-only" />
      </>,
    );
    expect(screen.getByText("≠ Param")).toBeInTheDocument();
    expect(screen.getByText("≠ Nets")).toBeInTheDocument();
    expect(screen.getByText("A only")).toBeInTheDocument();
    expect(screen.getByText("B only")).toBeInTheDocument();
    for (const el of container.querySelectorAll("span"))
      expect(el.className.split(" ").filter(Boolean).length).toBe(2);
  });

  it("signs deltas and describes the summary", () => {
    render(<DeltaBadge delta={-0.05} />);
    expect(screen.getByText("−5.0 %")).toBeInTheDocument();
    render(<SummaryPill topology="differs" differences={75} total={10} />);
    expect(screen.getByRole("status")).toHaveTextContent("Topology differs · 75 differences");
  });
});

describe("controls (REQ-UI-002)", () => {
  it("switches and segments expose aria-pressed", () => {
    const onChange = vi.fn();
    render(<Switch label="Merge parallel MOS" checked={false} onChange={onChange} />);
    fireEvent.click(screen.getByRole("button", { name: "Merge parallel MOS" }));
    expect(onChange).toHaveBeenCalledWith(true);
    const onSeg = vi.fn();
    render(
      <SegmentedControl
        label="Net names"
        value="ports"
        segments={[
          { value: "exact", label: "Exact" },
          { value: "ports", label: "Ports only" },
        ]}
        onChange={onSeg}
      />,
    );
    expect(screen.getByRole("button", { name: "Ports only" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "Exact" }));
    expect(onSeg).toHaveBeenCalledWith("exact");
  });

  it("reads values with units and SPICE suffixes", () => {
    const onChange = vi.fn();
    render(<UnitInput label="Drop caps below" value={1e-17} scale={1e-15} unit="fF" onChange={onChange} />);
    const input = screen.getByRole("textbox", { name: "Drop caps below" });
    expect(input).toHaveValue("0.01");
    fireEvent.change(input, { target: { value: "2" } });
    fireEvent.blur(input);
    expect(onChange).toHaveBeenLastCalledWith(2e-15);
    fireEvent.change(input, { target: { value: "abc" } });
    fireEvent.blur(input);
    expect(input).toHaveAttribute("aria-invalid", "true");
  });

  it("parameter chips toggle", () => {
    const onToggle = vi.fn();
    render(<ParamChip name="w" ignored onToggle={onToggle} />);
    const chip = screen.getByRole("button", { name: "w" });
    expect(chip).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(chip);
    expect(onToggle).toHaveBeenCalled();
  });
});

describe("facets and tabs", () => {
  it("lists values with counts and shows all on demand", () => {
    const onToggle = vi.fn();
    const options = Array.from({ length: 10 }, (_, i) => ({
      value: `m${i}`,
      label: `m${i}`,
      count: 10 - i,
      checked: i === 0,
    }));
    render(<FacetGroup title="Model" options={options} onToggle={onToggle} />);
    expect(screen.getAllByRole("checkbox")).toHaveLength(8);
    fireEvent.click(screen.getByRole("button", { name: "Show all (10)" }));
    expect(screen.getAllByRole("checkbox")).toHaveLength(10);
    fireEvent.click(screen.getByRole("checkbox", { name: /m3/ }));
    expect(onToggle).toHaveBeenCalledWith("m3");
  });

  it("moves between enabled tabs with the arrow keys", () => {
    const onSelect = vi.fn();
    render(
      <Tabs
        active="a"
        onSelect={onSelect}
        tabs={[
          { id: "a", label: "Devices", count: "3" },
          { id: "b", label: "Later", disabled: true },
          { id: "c", label: "Other" },
        ]}
      />,
    );
    expect(screen.getByRole("tab", { name: /Devices/ })).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(screen.getByRole("tab", { name: /Devices/ }), { key: "ArrowRight" });
    expect(onSelect).toHaveBeenCalledWith("c");
  });
});

describe("QueryBox", () => {
  it("highlights the query, shows errors and clears on Escape", () => {
    const onChange = vi.fn();
    const { container } = render(
      <QueryBox
        value="modle:x"
        label="Filter devices"
        placeholder="Instance, net, model or query"
        error={{
          start: 0,
          end: 5,
          message: "Unknown field `modle`. Did you mean `model`?",
          suggestion: "model",
        }}
        onChange={onChange}
      />,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Did you mean `model`?");
    expect(screen.getByRole("combobox")).toHaveAttribute("aria-invalid", "true");
    const field = container.querySelector('[aria-hidden="true"] span');
    expect(field?.textContent).toBe("modle");
    expect(field?.className).not.toBe("");
    fireEvent.keyDown(screen.getByRole("combobox"), { key: "Escape" });
    expect(onChange).toHaveBeenCalledWith("");
  });

  // A completion answer that arrives after the query was submitted must not
  // open the list again: Enter would then accept one of its items instead
  // of submitting the next query (an intermittent end-to-end failure).
  it("ignores completion answers that arrive too late", async () => {
    const onChange = vi.fn();
    const pending: ((v: {
      start: number;
      end: number;
      candidates: { text: string; kind: string }[];
    }) => void)[] = [];
    const complete = vi.fn(
      () =>
        new Promise<{ start: number; end: number; candidates: { text: string; kind: string }[] }>((r) =>
          pending.push(r),
        ),
    );
    render(
      <QueryBox
        value=""
        label="Filter devices"
        placeholder="query"
        error={null}
        onChange={onChange}
        complete={complete as never}
      />,
    );
    const box = screen.getByRole("combobox");
    fireEvent.change(box, { target: { value: "type:nmos" } });
    fireEvent.keyDown(box, { key: "Enter" });
    expect(onChange).toHaveBeenLastCalledWith("type:nmos");
    // The answer to "type:nmos" arrives now.
    await act(async () => pending[0]!({ start: 5, end: 9, candidates: [{ text: "nmos", kind: "value" }] }));
    expect(screen.queryByRole("listbox")).toBeNull();
    fireEvent.change(box, { target: { value: "modle:nch" } });
    // The answer to the first request arrives after the second request.
    await act(async () => pending[0]!({ start: 5, end: 9, candidates: [{ text: "nmos", kind: "value" }] }));
    expect(screen.queryByRole("listbox")).toBeNull();
    fireEvent.keyDown(box, { key: "Enter" });
    expect(onChange).toHaveBeenLastCalledWith("modle:nch");
  });
});
