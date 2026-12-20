import { useCallback, useEffect, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type { DeviceDetail, Waiver, WaiverList } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { Dialog } from "../../components/Dialog";
import { Drawer } from "../../components/Display";
import { strings } from "../../strings";
import styles from "./Waivers.module.css";

/** What a waiver targets, in one line. */
export function waiverText(w: Waiver): string {
  const t = strings.waivers;
  if (w.query) return w.query;
  const g = w.target!;
  let s = t.target(g.kind, g.a.join("–"), g.b.join("–"));
  if (w.expect && w.param) s += " · " + t.expect(w.param, w.expect.a, w.expect.b);
  else if (w.param) s += " · " + t.onlyParam(w.param);
  return s;
}

/**
 * Waivers panel (specs/comparison/waivers.md#ui): the file in use, every
 * waiver with its state for the run, editing the reason and deleting.
 */
export function WaiversDrawer({ run, onClose }: { run: string; onClose: () => void }) {
  const t = strings.waivers;
  const [list, setList] = useState<WaiverList | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [path, setPath] = useState("");
  const update = useCallback((p: Promise<WaiverList>) => {
    p.then(
      (l) => {
        setList(l);
        setError(null);
      },
      (e: unknown) => setError(errorMessage(e)),
    );
  }, []);
  useEffect(() => update(api.waivers(run)), [run, update]);

  return (
    <Drawer title={t.title} onClose={onClose} sizeKey="waivers">
      <div className={styles.body}>
        {list && (
          <div className={styles.file}>
            <span>{t.file}</span>
            {list.file ? (
              <span className={styles.path} data-testid="waiver-file">
                {list.file}
              </span>
            ) : (
              <span>{t.noFile}</span>
            )}
            {list.file && (
              <span>
                {[list.default && t.defaultFile, !list.exists && t.notCreated].filter(Boolean).join(" · ")}
              </span>
            )}
          </div>
        )}
        <form
          className={styles.row}
          onSubmit={(e) => {
            e.preventDefault();
            if (path.trim()) update(api.setWaiversFile(path.trim()));
          }}
        >
          <input
            className={styles.input}
            aria-label={t.otherFileLabel}
            placeholder={t.otherFile}
            value={path}
            spellCheck={false}
            onChange={(e) => setPath(e.target.value)}
          />
          <Button type="submit" size={36} disabled={!path.trim()}>
            {t.use}
          </Button>
          {list && !list.default && (
            <Button size={36} onClick={() => update(api.setWaiversFile(""))}>
              {t.useDefault}
            </Button>
          )}
        </form>
        {error && <Callout variant="danger">{error}</Callout>}
        {list?.error && <Callout variant="danger">{list.error}</Callout>}
        {list?.warnings.map((w) => (
          <Callout key={w} variant="warning">
            {w}
          </Callout>
        ))}
        {list && list.waivers.length === 0 && !list.error && <p className={styles.hint}>{t.empty}</p>}
        <ul className={styles.list} aria-label={t.title}>
          {list?.waivers.map((w) => (
            <WaiverItem
              // A new reason from the server resets the field.
              key={`${w.id}\u0000${w.reason}`}
              w={w}
              onReason={(r) => update(api.setWaiverReason(w.id, r))}
              onDelete={() => update(api.deleteWaiver(w.id))}
            />
          ))}
        </ul>
      </div>
    </Drawer>
  );
}

function WaiverItem({
  w,
  onReason,
  onDelete,
}: {
  w: Waiver;
  onReason: (r: string) => void;
  onDelete: () => void;
}) {
  const t = strings.waivers;
  const [reason, setReason] = useState(w.reason);
  const [confirm, setConfirm] = useState(false);
  return (
    <li className={styles.item} aria-label={w.id}>
      <div className={styles.itemHead}>
        {w.status && (
          <span className={`${styles.status} ${styles[w.status] ?? ""}`}>{t.status[w.status]}</span>
        )}
        <span className={styles.id}>{w.id}</span>
        <span className={styles.what}>{waiverText(w)}</span>
        {w.rows > 0 && <span className={styles.message}>{t.rows(w.rows)}</span>}
      </div>
      {w.message && <span className={styles.message}>{w.message}</span>}
      <form
        className={styles.row}
        onSubmit={(e) => {
          e.preventDefault();
          onReason(reason);
        }}
      >
        <input
          className={styles.input}
          aria-label={`${t.reason} ${w.id}`}
          placeholder={t.reason}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
        <Button type="submit" size={32} disabled={reason.trim() === w.reason}>
          {t.save}
        </Button>
        {confirm ? (
          <>
            <span className={styles.message} role="alert">
              {t.confirmRemove(w.id)}
            </span>
            <Button size={32} variant="danger" onClick={onDelete}>
              {t.remove}
            </Button>
            <Button size={32} onClick={() => setConfirm(false)}>
              {strings.common.cancel}
            </Button>
          </>
        ) : (
          <Button size={32} onClick={() => setConfirm(true)}>
            {t.remove}
          </Button>
        )}
      </form>
    </li>
  );
}

/** Asks for the reason of Mark as expected and creates the waivers. */
export function MarkExpectedDialog({
  run,
  detail,
  params,
  onClose,
  onDone,
}: {
  run: string;
  detail: DeviceDetail;
  params: string[];
  onClose: () => void;
  onDone: () => void;
}) {
  const t = strings.detail;
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const mismatch = detail.row.status === "mismatch" && params.length > 0;
  const submit = async () => {
    setBusy(true);
    try {
      await api.markExpected({ run, row: detail.row.id, reason: reason.trim() });
      onDone();
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  };
  return (
    <Dialog title={t.markTitle} closeLabel={strings.common.close} onClose={onClose}>
      <form
        className={styles.dialogBody}
        onSubmit={(e) => {
          e.preventDefault();
          if (!busy) void submit();
        }}
      >
        <p className={styles.hint}>{mismatch ? t.markParams(params.join(", ")) : t.markPair}</p>
        <label className={styles.label}>
          <span>{t.markReason}</span>
          <input className={styles.input} value={reason} onChange={(e) => setReason(e.target.value)} />
        </label>
        {error && <Callout variant="danger">{error}</Callout>}
        <div className={styles.actions}>
          <Button onClick={onClose}>{strings.common.cancel}</Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {t.markConfirm}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

/**
 * Mark as expected on a library row: the whole row, or one card or
 * section parameter (specs/ui/screens/models.md#detail-panel).
 */
export function MarkLibraryDialog({
  run,
  row,
  param,
  hint,
  setting,
  onClose,
  onDone,
}: {
  run: string;
  row: number;
  param?: string;
  hint: string;
  /** Marks a settings row of a netlist run instead of a library row. */
  setting?: boolean;
  onClose: () => void;
  onDone: () => void;
}) {
  const t = strings.detail;
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    setBusy(true);
    try {
      await api.markExpected(
        setting
          ? { run, row, reason: reason.trim(), setting: true }
          : { run, row, reason: reason.trim(), library: true, param },
      );
      onDone();
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  };
  return (
    <Dialog title={t.markTitle} closeLabel={strings.common.close} onClose={onClose}>
      <form
        className={styles.dialogBody}
        onSubmit={(e) => {
          e.preventDefault();
          if (!busy) void submit();
        }}
      >
        <p className={styles.hint}>{hint}</p>
        <label className={styles.label}>
          <span>{t.markReason}</span>
          <input className={styles.input} value={reason} onChange={(e) => setReason(e.target.value)} />
        </label>
        {error && <Callout variant="danger">{error}</Callout>}
        <div className={styles.actions}>
          <Button onClick={onClose}>{strings.common.cancel}</Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {t.markConfirm}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
