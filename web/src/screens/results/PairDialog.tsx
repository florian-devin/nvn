import { useEffect, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type { DeviceDetail, DevicePair, DeviceRow, QueryError } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { Dialog } from "../../components/Dialog";
import { StatusBadge } from "../../components/Display";
import { QueryBox } from "../../components/QueryBox";
import { strings } from "../../strings";
import styles from "./PairDialog.module.css";

/** Number of candidates listed at once. */
const limit = 100;

/**
 * Pair with… (specs/ui/screens/devices.md#pairing-devices-by-hand): picks
 * a device of the other side for the device of the selected row.
 */
export function PairDialog({
  run,
  detail,
  onClose,
  onPair,
}: {
  run: string;
  detail: DeviceDetail;
  onClose: () => void;
  /**
   * Called with the new pair and the manual pairs it replaces (entries
   * as written).
   */
  onPair: (pair: DevicePair, drop: DevicePair[]) => void;
}) {
  const t = strings.pair;
  const row = detail.row;
  // The side the candidates come from: B for a row with an A device.
  const other = row.a ? "b" : "a";
  const mine = row.a ? "a" : "b";
  const path = (row.a ?? row.b)!.path;
  // Only a device of the same kind can be paired (REQ-CMP-045).
  const [q, setQ] = useState(`status:${other}-only type:${row.type}`);
  const [rows, setRows] = useState<DeviceRow[] | null>(null);
  const [total, setTotal] = useState(0);
  const [qError, setQError] = useState<QueryError | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [chosen, setChosen] = useState(detail.closest);

  useEffect(() => {
    const ctl = new AbortController();
    api.devices(run, { q, sort: "instance", desc: false, offset: 0, limit, facets: [] }, ctl.signal).then(
      (p) => {
        if (p.error) {
          setQError(p.error);
          return;
        }
        setQError(null);
        setError(null);
        setRows(p.rows);
        setTotal(p.total);
      },
      (e: unknown) => {
        if (!ctl.signal.aborted) setError(errorMessage(e));
      },
    );
    return () => ctl.abort();
  }, [run, q]);

  // Devices of the other side and of the same kind, the closest
  // candidate first.
  const candidates = (rows ?? []).filter((r) => r[other] && r.id !== row.id && r.type === row.type);
  const closest = candidates.findIndex((r) => r[other]!.path === detail.closest);
  if (closest > 0) candidates.unshift(...candidates.splice(closest, 1));
  // A choice that the query no longer lists is not pairable.
  const picked = candidates.find((r) => r[other]!.path === chosen);

  return (
    <Dialog
      title={t.title(path, other.toUpperCase())}
      closeLabel={strings.common.close}
      onClose={onClose}
      wide
    >
      <form
        className={styles.body}
        onSubmit={(e) => {
          e.preventDefault();
          if (!picked) return;
          const drop = [row.device_map, picked.device_map].filter((x): x is DevicePair => !!x);
          onPair(mine === "a" ? { a: path, b: chosen } : { a: chosen, b: path }, drop);
        }}
      >
        <p className={styles.hint}>{t.hint}</p>
        <QueryBox
          value={q}
          label={t.query}
          placeholder={t.placeholder}
          error={qError}
          onChange={setQ}
          complete={(text, cursor) => api.complete("devices", text, cursor, run)}
        />
        {error && <Callout variant="danger">{error}</Callout>}
        {rows === null && !error && <p className={styles.hint}>{t.loading}</p>}
        {rows !== null && candidates.length === 0 && <p className={styles.hint}>{t.none}</p>}
        {candidates.length > 0 && (
          <ul className={styles.list} aria-label={t.list}>
            {candidates.map((r) => {
              const dev = r[other]!;
              const partner = r[mine];
              return (
                <li key={r.id} className={r === picked ? `${styles.item} ${styles.chosen}` : styles.item}>
                  <label className={styles.option}>
                    <input
                      type="radio"
                      name="pair-candidate"
                      value={dev.path}
                      checked={r === picked}
                      onChange={() => setChosen(dev.path)}
                    />
                    <StatusBadge status={r.status} />
                    <span className={styles.faint}>
                      {strings.types[r.type as keyof typeof strings.types] ?? r.type}
                    </span>
                    <span className={styles.faint}>{dev.model}</span>
                    <span className={styles.path}>{dev.path}</span>
                    {dev.path === detail.closest && <span className={styles.faint}>({t.closest})</span>}
                    {partner && <span className={styles.faint}>{t.pairedWith(partner.path)}</span>}
                  </label>
                </li>
              );
            })}
          </ul>
        )}
        {total > (rows?.length ?? 0) && <p className={styles.hint}>{t.more(rows?.length ?? 0, total)}</p>}
        <div className={styles.actions}>
          <Button onClick={onClose}>{strings.common.cancel}</Button>
          <Button type="submit" variant="primary" disabled={!picked}>
            {t.confirm}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
