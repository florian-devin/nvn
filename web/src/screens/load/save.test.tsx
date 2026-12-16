import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { api } from "../../api/client";
import { SaveFileDialog } from "./dialogs";

const listing = {
  path: "/home/u/reports",
  parent: "/home/u",
  entries: [{ name: "old.html", dir: false, size: 10, mod_time: "", hint: "" }],
  recent: [],
};

// Covers: REQ-UI-023
describe("SaveFileDialog", () => {
  let posts: { path: string; overwrite: boolean }[];
  beforeEach(() => {
    posts = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.startsWith("/api/v1/fs/list")) return new Response(JSON.stringify(listing));
        if (url === "/api/v1/runs/r1/export" && init?.method === "POST") {
          const body = JSON.parse(init.body as string) as {
            path: string;
            overwrite: boolean;
            format: string;
          };
          expect(body.format).toBe("html");
          posts.push({ path: body.path, overwrite: body.overwrite });
          if (!body.overwrite)
            return new Response(
              JSON.stringify({
                error: {
                  code: "API-E-EXISTS",
                  message: "exists",
                  details: { path: "/home/u/reports/old.html" },
                },
              }),
              { status: 409 },
            );
          return new Response(JSON.stringify({ path: body.path }));
        }
        return new Response("{}", { status: 404 });
      }),
    );
  });
  afterEach(() => vi.unstubAllGlobals());

  it("writes on the host, confirms a replacement and shows the path", async () => {
    const onClose = vi.fn();
    render(
      <SaveFileDialog
        what="the HTML report"
        save={(path, overwrite) => api.exportTo("r1", { format: "html" }, path, overwrite)}
        onClose={onClose}
      />,
    );
    expect(screen.getByRole("dialog", { name: "Save the HTML report" })).toBeInTheDocument();
    // A click on a file takes its name.
    fireEvent.click(await screen.findByRole("button", { name: /old\.html/ }));
    expect(screen.getByRole("textbox", { name: "File name" })).toHaveValue("old.html");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(
      await screen.findByText("/home/u/reports/old.html already exists. Replace it?"),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Saved to /home/u/reports/old.html");
    expect(posts).toEqual([
      { path: "/home/u/reports/old.html", overwrite: false },
      { path: "/home/u/reports/old.html", overwrite: true },
    ]);
  });

  it("sends the folder when the name is empty (default file name)", async () => {
    render(
      <SaveFileDialog
        what="the HTML report"
        save={(path, overwrite) => api.exportTo("r1", { format: "html" }, path, overwrite)}
        onClose={() => {}}
      />,
    );
    await screen.findByRole("button", { name: /old\.html/ });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await screen.findByText(/already exists/);
    expect(posts[0]).toEqual({ path: "/home/u/reports", overwrite: false });
  });
});
