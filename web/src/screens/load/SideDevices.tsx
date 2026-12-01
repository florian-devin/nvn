import { useEffect, useState } from "react";
import { api, errorMessage, type SideLetter } from "../../api/client";
import type { QueryError, SideDevicePage } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { Drawer } from "../../components/Display";
import { QueryBox } from "../../components/QueryBox";
import { count } from "../../lib/format";
import { useSettings } from "../../lib/settings";
import { strings } from "../../strings";
import styles from "./SideDevices.module.css";

type SortKey = "instance" | "type" | "model";

/**
 * Browse devices (specs/filtering/overview.md#exploring-one-side): the
 * devices of one side before comparing, with the fields of scope
 * filters.
 */
export function SideDevicesDrawer({
  letter,
  generation,
  onClose,
}: {
  letter: SideLetter;
  generation: number;
  onClose: () => void;
}) {
  const t = strings.load.sideDevices;
  const pageSize = useSettings().settings.page_size;
  const [q, setQ] = useState("");
  const [sort, setSort] = useState<SortKey>("instance");
  const [desc, setDesc] = useState(false);
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<SideDevicePage | null>(null);
  const [queryError, setQueryError] = useState<QueryError | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    api
      .sideDevices(letter, { q, sort: `${sort}${desc ? ":desc" : ""}`, offset, limit: pageSize }, ctl.signal)
      .then(
        (p) => {
          setQueryError(p.error);
          setPage(p);
          setError(null);
        },
        (e: unknown) => {
          if ((e as Error).name !== "AbortError") setError(errorMessage(e));
        },
      );
    return () => ctl.abort();
  }, [letter, generation, q, sort, desc, offset, pageSize]);
  const header = (key: SortKey, label: string) => (
    <th
      scope="col"
      aria-sort={sort === key ? (desc ? "descending" : "ascending") : "none"}
      className={styles.sortable}
      onClick={() => {
        if (sort === key) setDesc(!desc);
        else {
          setSort(key);
          setDesc(false);
        }
        setOffset(0);
      }}
    >
      {label}
      {sort === key ? (desc ? " ↓" : " ↑") : ""}
    </th>
  );
  return (
    <Drawer title={t.title(letter.toUpperCase())} onClose={onClose} wide sizeKey="side-devices">
      <div className={styles.body}>
        <p className={styles.lead}>{t.lead}</p>
        <QueryBox
          value={q}
          label={t.queryLabel}
          placeholder={t.query}
          error={queryError}
          onChange={(next) => {
            setQ(next);
            setOffset(0);
          }}
          complete={(text, cursor) => api.complete("scope", text, cursor, "")}
        />
        {error && <Callout variant="danger">{error}</Callout>}
        {page && (
          <>
            <div className={styles.scroll}>
              <table className={styles.table}>
                <thead>
                  <tr>
                    {header("instance", t.instance)}
                    {header("type", t.type)}
                    {header("model", t.model)}
                    <th scope="col">{t.nets}</th>
                    <th scope="col">{t.params}</th>
                    <th scope="col">{t.source}</th>
                  </tr>
                </thead>
                <tbody>
                  {page.rows.map((r) => (
                    <tr key={r.id}>
                      <td className={styles.mono}>{r.path}</td>
                      <td>{r.type}</td>
                      <td className={styles.mono}>{r.model}</td>
                      <td className={styles.mono}>{r.pins.map((p) => `${p.role}=${p.net}`).join(" ")}</td>
                      <td className={styles.mono}>
                        {r.params.map((p) => `${p.name || "value"}=${p.value}`).join(" ")}
                      </td>
                      <td className={styles.faint}>{r.source}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {page.rows.length === 0 && <p className={styles.faint}>{t.none}</p>}
            </div>
            <div className={styles.footer}>
              <span className={styles.faint} role="status">
                {page.total > 0
                  ? t.shown(
                      count(offset + 1),
                      count(Math.min(offset + pageSize, page.total)),
                      count(page.total),
                    )
                  : t.none}
              </span>
              <Button
                size={32}
                disabled={offset === 0}
                onClick={() => setOffset(Math.max(0, offset - pageSize))}
              >
                {t.previous}
              </Button>
              <Button
                size={32}
                disabled={offset + pageSize >= page.total}
                onClick={() => setOffset(offset + pageSize)}
              >
                {t.next}
              </Button>
            </div>
          </>
        )}
      </div>
    </Drawer>
  );
}
