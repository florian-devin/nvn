import { useEffect, useRef, useState } from "react";
import { api, ApiRequestError, errorMessage } from "../api/client";
import { filterView, useSettings } from "../lib/settings";
import { strings } from "../strings";
import { Button } from "./Button";
import { Callout } from "./Callout";
import { Dialog } from "./Dialog";
import { Icon } from "./Icon";
import styles from "./SavedFiltersMenu.module.css";

/**
 * Saved filters menu next to a query box
 * (specs/filtering/overview.md#saved-filters): apply a saved filter of
 * the view, or save the current query with a name.
 */
export function SavedFiltersMenu({
  tab,
  query,
  onApply,
}: {
  tab: string;
  query: string;
  onApply: (q: string) => void;
}) {
  const t = strings.savedFilters;
  const { settings, setSettings } = useSettings();
  const view = filterView(tab);
  const [open, setOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open]);
  const filters = settings.filters.filter((f) => f.view === view);
  return (
    <div
      className={styles.menu}
      ref={ref}
      onKeyDown={(e) => {
        if (e.key === "Escape" && open) {
          e.stopPropagation();
          setOpen(false);
        }
      }}
    >
      <Button size={32} aria-haspopup="true" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <Icon name="bookmark" size={14} />
        {t.button}
      </Button>
      {open && (
        <ul className={styles.list} aria-label={t.button}>
          {filters.map((f) => (
            <li key={f.name}>
              <button
                type="button"
                className={styles.item}
                title={f.query}
                onClick={() => {
                  setOpen(false);
                  onApply(f.query);
                }}
              >
                <span className={styles.name}>
                  {f.name}
                  {f.builtin && <span className={styles.tag}>{t.builtin}</span>}
                </span>
                <span className={styles.query}>{f.query}</span>
              </button>
            </li>
          ))}
          {filters.length === 0 && <li className={styles.empty}>{t.empty}</li>}
          <li className={styles.separator} role="separator" />
          <li>
            <button
              type="button"
              className={styles.item}
              disabled={!query.trim() || !settings.editable}
              title={settings.editable ? undefined : t.notEditable}
              onClick={() => {
                setOpen(false);
                setSaving(true);
              }}
            >
              <span className={styles.name}>{t.save}</span>
            </button>
          </li>
        </ul>
      )}
      {saving && (
        <SaveFilterDialog
          view={view}
          query={query}
          onClose={() => setSaving(false)}
          onSaved={(s) => {
            setSettings(s);
            setSaving(false);
          }}
        />
      )}
    </div>
  );
}

function SaveFilterDialog({
  view,
  query,
  onClose,
  onSaved,
}: {
  view: string;
  query: string;
  onClose: () => void;
  onSaved: (s: Awaited<ReturnType<typeof api.saveFilter>>) => void;
}) {
  const t = strings.savedFilters;
  const [name, setName] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const save = async (overwrite: boolean) => {
    setError(null);
    try {
      onSaved(await api.saveFilter(view, name.trim(), { query, rename: "", overwrite }));
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === "FLT-E-FILTER-EXISTS") setConfirm(true);
      else setError(errorMessage(e));
    }
  };
  return (
    <Dialog title={t.saveTitle} closeLabel={strings.common.close} onClose={onClose}>
      <form
        className={styles.dialog}
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) void save(confirm);
        }}
      >
        <label className={styles.field}>
          <span>{t.name}</span>
          <input
            className={styles.input}
            value={name}
            maxLength={100}
            onChange={(e) => {
              setName(e.target.value);
              setConfirm(false);
            }}
          />
        </label>
        <div className={styles.field}>
          <span>{t.query}</span>
          <code className={styles.code}>{query}</code>
        </div>
        {confirm && <Callout variant="warning">{t.exists(name.trim())}</Callout>}
        {error && <Callout variant="danger">{error}</Callout>}
        <div className={styles.actions}>
          <Button onClick={onClose}>{strings.common.cancel}</Button>
          <Button type="submit" variant="primary" disabled={!name.trim()}>
            {confirm ? t.replace : t.submit}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
