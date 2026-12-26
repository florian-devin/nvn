import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { api } from "../../api/client";
import type { FsList } from "../../api/types.gen";
import { FileBrowserDialog } from "./dialogs";

const env = globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean };

// Covers: REQ-IN-002
describe("FileBrowserDialog", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    env.IS_REACT_ACT_ENVIRONMENT = true;
  });

  // A value written after the check of the focus could land in the field
  // once the user has it, and merge with what they type.
  it("writes the folder in the field as soon as the listing arrives", async () => {
    let answer: (l: FsList) => void = () => {};
    const listing = new Promise<FsList>((resolve) => (answer = resolve));
    vi.spyOn(api, "fsList").mockReturnValue(listing);
    render(<FileBrowserDialog start="/home/u/" onClose={() => {}} onChoose={() => {}} />);
    const field = screen.getByRole("textbox", { name: "Folder" });
    expect(field).toHaveValue("");
    // Outside act, React renders in a later task, as in a browser.
    env.IS_REACT_ACT_ENVIRONMENT = false;
    answer({ path: "/home/u", parent: "/home", entries: [], recent: [] });
    await listing; // the dialog's own handler, registered first, has run
    expect(field).toHaveValue("/home/u");
  });

  it("leaves the field alone while the user is in it", async () => {
    let answer: (l: FsList) => void = () => {};
    const listing = new Promise<FsList>((resolve) => (answer = resolve));
    vi.spyOn(api, "fsList").mockReturnValue(listing);
    render(<FileBrowserDialog start="/home/u/" onClose={() => {}} onChoose={() => {}} />);
    const field = screen.getByRole("textbox", { name: "Folder" });
    field.focus();
    answer({ path: "/home/u", parent: "/home", entries: [], recent: [] });
    expect(await screen.findByRole("list", { name: "/home/u" })).toBeInTheDocument();
    expect(field).toHaveValue("");
  });
});
