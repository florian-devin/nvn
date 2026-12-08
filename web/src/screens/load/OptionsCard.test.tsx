import { describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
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

function card(
  a: Record<string, unknown>,
  b: Record<string, unknown>,
  onChange: (o: CompareOptions) => void = () => {},
) {
  render(
    <OptionsCard
      options={options}
      initial={options}
      origins={{}}
      presets={[]}
      sides={{ a: side(a), b: side(b) }}
      onChange={onChange}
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

  it("turns model matching off with the Match model names switch", () => {
    let got: CompareOptions | undefined;
    card({}, {}, (o) => (got = o));
    const sw = screen.getByRole("button", { name: "Match model names" });
    expect(sw.getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(sw);
    expect(got?.match_model).toBe(false);
  });
});
