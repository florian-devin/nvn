import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import type { CompareOptions, Side } from "../../api/types.gen";
import { OptionsCard } from "./OptionsCard";

const options = {
  preset: "",
  ignore_instance_names: true,
  net_names: "ports",
  hierarchy: "flatten",
  fold_parasitics: true,
  merge_caps: true,
  merge_parallel_mos: true,
  merge_series_r: false,
  min_cap: 0,
  tolerance: 0.005,
  ignore_params: [],
  ignore_params_for: [],
  exclude: [],
  extra: [],
} as CompareOptions;

const side = (summary: Record<string, unknown>) => ({ summary }) as unknown as Side;

function card(a: Record<string, unknown>, b: Record<string, unknown>) {
  render(
    <OptionsCard
      options={options}
      initial={options}
      origins={{}}
      presets={[]}
      sides={{ a: side(a), b: side(b) }}
      onChange={() => {}}
    />,
  );
}

describe("OptionsCard", () => {
  // REQ-CMP-022
  it("says that every cell is compared when a side has no top cell", () => {
    card(
      { flat: true, no_top: true, root_cells: ["inv", "nand2"] },
      { flat: true, no_top: false, root_cells: [] },
    );
    expect(screen.getByText(/A has no top cell: every subcircuit is compared/)).toBeTruthy();
    expect(screen.queryByText(/only Flatten both is available/)).toBeNull();
  });

  it("keeps the flat-side reason when every side has a top cell", () => {
    card({ flat: true, no_top: false, root_cells: [] }, { flat: false, no_top: false, root_cells: [] });
    expect(screen.queryByText(/no top cell/)).toBeNull();
  });
});
