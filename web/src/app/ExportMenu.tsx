import { useEffect, useRef, useState } from "react";
import { api } from "../api/client";
import { Icon } from "../components/Icon";
import { parseHash } from "../lib/nav";
import { strings } from "../strings";
import styles from "./App.module.css";

const defaultDevicesQuery = "status:mismatch,conn,a-only,b-only";

const csvViews: Record<string, { view: string; label: string }> = {
  devices: { view: "devices", label: "Devices" },
  capacitance: { view: "capacitance", label: "Capacitance" },
  nets: { view: "nets", label: "Net mapping" },
  subckts: { view: "subcircuits", label: "Subcircuits" },
  source: { view: "devices", label: "Devices" },
  models: { view: "models", label: "Models" },
  sections: { view: "sections", label: "Sections" },
};

/**
 * Export report menu of the results header
 * (specs/ui/screens/results-shell.md#header): HTML report, CSV of the
 * current view, JSON. The current tab and query are read from the URL
 * fragment when the menu opens.
 */
export function ExportMenu({ run }: { run: string }) {
  const t = strings.header;
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open]);
  const nav = parseHash(window.location.hash);
  const tab = nav?.screen === "results" ? nav.tab : "devices";
  const devicesQuery = tab === "devices" || tab === "models" ? (nav?.view["q"] ?? "") : "";
  const csv = csvViews[tab] ?? csvViews["devices"]!;
  // The Devices view lists unwaived differences when its query has no
  // status clause (specs/filtering/overview.md): the CSV lists the same
  // rows. The HTML report lists differences first anyway.
  const csvQuery = devicesQuery.trim() || defaultDevicesQuery;
  const items = [
    { label: t.exportHtml, hint: t.exportHtmlHint, href: api.exportUrl(run, "html", "", devicesQuery) },
    {
      label: t.exportCsv,
      hint: t.exportCsvHint(csv.label),
      href: api.exportUrl(
        run,
        "csv",
        csv.view,
        csv.view === "devices" ? csvQuery : csv.view === "models" ? devicesQuery : "",
      ),
    },
    { label: t.exportJson, hint: t.exportJsonHint, href: api.exportUrl(run, "json") },
  ];
  return (
    <div
      className={styles.exportMenu}
      ref={ref}
      onKeyDown={(e) => {
        if (e.key === "Escape" && open) {
          e.stopPropagation();
          setOpen(false);
          ref.current?.querySelector("button")?.focus();
        }
      }}
    >
      <button
        type="button"
        className={styles.export}
        aria-haspopup="true"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
      >
        <Icon name="download" size={16} />
        {t.export}
      </button>
      {open && (
        <ul className={styles.exportList} aria-label={t.export}>
          {items.map((i) => (
            <li key={i.label}>
              <a href={i.href} download className={styles.exportItem} onClick={() => setOpen(false)}>
                <span className={styles.exportLabel}>{i.label}</span>
                <span className={styles.exportHint}>{i.hint}</span>
              </a>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
