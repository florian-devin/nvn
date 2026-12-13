import { useEffect, useRef, useState } from "react";
import { api } from "../api/client";
import { Icon } from "../components/Icon";
import { parseHash } from "../lib/nav";
import { strings } from "../strings";
import styles from "./App.module.css";

const defaultDevicesQuery = "status:mismatch,conn,a-only,b-only";
const defaultModelsQuery = "status:mismatch,a-only,b-only";

/** Whether a query has a status clause (as the server tells the default rows). */
function hasStatus(q: string): boolean {
  return /(^|[\s(!-])status\s*[:=]/i.test(q);
}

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
export function ExportMenu({ run, library = false }: { run: string; library?: boolean }) {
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
  // In a library run the Subcircuits tab is the Models view of the cells.
  const cells = library && tab === "subckts";
  const devicesQuery = tab === "devices" || tab === "models" || cells ? (nav?.view["q"] ?? "") : "";
  const csv = cells ? csvViews["models"]! : (csvViews[tab] ?? csvViews["devices"]!);
  // The Devices and Models views list unwaived differences when their
  // query has no status clause (specs/filtering/overview.md): the CSV
  // lists the same rows. The HTML report lists differences first anyway.
  const tabQuery = cells
    ? devicesQuery.trim()
      ? `kind:subckt (${devicesQuery})`
      : "kind:subckt"
    : devicesQuery;
  const csvQuery =
    csv.view === "devices"
      ? devicesQuery.trim() || defaultDevicesQuery
      : csv.view === "models"
        ? hasStatus(tabQuery)
          ? tabQuery
          : `${defaultModelsQuery} ${tabQuery}`.trim()
        : "";
  const items = [
    { label: t.exportHtml, hint: t.exportHtmlHint, href: api.exportUrl(run, "html", "", tabQuery) },
    {
      label: t.exportCsv,
      hint: t.exportCsvHint(csv.label),
      href: api.exportUrl(run, "csv", csv.view, csvQuery),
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
