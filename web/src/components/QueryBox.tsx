import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import type { QueryCandidate, QueryError } from "../api/types.gen";
import { cssKey } from "../lib/format";
import { tokenize } from "../lib/queryText";
import { strings } from "../strings";
import { Icon } from "./Icon";
import styles from "./QueryBox.module.css";

interface QueryBoxProps {
  value: string;
  placeholder: string;
  label: string;
  error: QueryError | null;
  /** Called with the text after a short pause or on Enter. */
  onChange: (q: string) => void;
  complete?: (
    q: string,
    cursor: number,
  ) => Promise<{ start: number; end: number; candidates: QueryCandidate[] }>;
}

/**
 * Query input with syntax highlighting, completion and inline errors
 * (specs/ui/components.md). "/" focuses it; Esc clears it.
 */
export function QueryBox({ value, placeholder, label, error, onChange, complete }: QueryBoxProps) {
  const [text, setText] = useState(value);
  const [items, setItems] = useState<QueryCandidate[]>([]);
  const [range, setRange] = useState<[number, number]>([0, 0]);
  const [active, setActive] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const overlay = useRef<HTMLDivElement>(null);
  const listId = useId();
  const errId = useId();
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);

  const [prev, setPrev] = useState(value);
  if (prev !== value) {
    setPrev(value);
    setText(value);
  }

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      const typing = t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT");
      if (e.key === "/" && !typing) {
        e.preventDefault();
        input.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const schedule = (q: string) => {
    clearTimeout(timer.current);
    timer.current = setTimeout(() => onChange(q), 300);
  };

  // Completion answers arrive late: only the answer to the latest request
  // is shown, and none after the query was submitted, cleared or
  // completed (a stale list would make Enter accept one of its items).
  const request = useRef(0);
  const dropSuggestions = () => {
    request.current++;
    setItems([]);
  };

  const suggest = (q: string, cursor: number) => {
    if (!complete) return;
    const id = ++request.current;
    complete(q, cursor).then(
      (c) => {
        if (id !== request.current) return;
        setItems(c.candidates);
        setRange([c.start, c.end]);
        setActive(0);
      },
      () => {
        if (id === request.current) setItems([]);
      },
    );
  };

  const accept = (c: QueryCandidate) => {
    const [s, e] = range;
    const insert = c.text + (c.kind === "field" ? (c.text.endsWith(".") ? "" : ":") : " ");
    const q = text.slice(0, s) + insert + text.slice(e).replace(/^\S*/, "");
    setText(q);
    dropSuggestions();
    schedule(q);
    requestAnimationFrame(() => {
      const pos = s + insert.length;
      input.current?.setSelectionRange(pos, pos);
      if (c.kind === "field") suggest(q, pos);
    });
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (items.length > 0) {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setActive((active + 1) % items.length);
        return;
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        setActive((active + items.length - 1) % items.length);
        return;
      }
      if (e.key === "Tab" || (e.key === "Enter" && items[active])) {
        const c = items[active];
        if (c) {
          e.preventDefault();
          accept(c);
          return;
        }
      }
    }
    if (e.key === "Enter") {
      clearTimeout(timer.current);
      dropSuggestions();
      onChange(text);
    } else if (e.key === "Escape") {
      e.stopPropagation();
      if (items.length) {
        dropSuggestions();
      } else {
        dropSuggestions();
        setText("");
        clearTimeout(timer.current);
        onChange("");
      }
    }
  };

  const tokens = tokenize(text);
  return (
    <div className={styles.box}>
      <div className={`${styles.field} ${error ? styles.invalid : ""}`}>
        <Icon name="search" size={16} className={styles.icon} />
        <div className={styles.stack}>
          <div ref={overlay} className={styles.overlay} aria-hidden="true">
            {tokens.map((t) => {
              const bad = error && t.start < error.end && t.end > error.start;
              return (
                <span key={t.start} className={`${styles[cssKey("tok-" + t.kind)]} ${bad ? styles.bad : ""}`}>
                  {t.text}
                </span>
              );
            })}
          </div>
          <input
            ref={input}
            className={styles.input}
            value={text}
            placeholder={placeholder}
            aria-label={label}
            aria-invalid={!!error}
            aria-describedby={error ? errId : undefined}
            aria-autocomplete="list"
            aria-controls={items.length ? listId : undefined}
            aria-expanded={items.length > 0}
            role="combobox"
            spellCheck={false}
            autoComplete="off"
            onChange={(e) => {
              setText(e.target.value);
              schedule(e.target.value);
              suggest(e.target.value, e.target.selectionStart ?? e.target.value.length);
            }}
            onScroll={(e) => {
              if (overlay.current) overlay.current.scrollLeft = e.currentTarget.scrollLeft;
            }}
            onKeyUp={(e) => {
              if (overlay.current) overlay.current.scrollLeft = e.currentTarget.scrollLeft;
            }}
            onKeyDown={onKeyDown}
            onBlur={() => setTimeout(dropSuggestions, 150)}
          />
        </div>
        {text && (
          <button
            type="button"
            className={styles.clear}
            aria-label={strings.devices.clearQuery}
            onClick={() => {
              setText("");
              onChange("");
            }}
          >
            <Icon name="close" size={14} />
          </button>
        )}
      </div>
      {items.length > 0 && (
        <ul id={listId} role="listbox" className={styles.list}>
          {items.map((c, i) => (
            <li
              key={c.text}
              role="option"
              aria-selected={i === active}
              className={styles.item}
              onMouseDown={(e) => {
                e.preventDefault();
                accept(c);
              }}
            >
              <span className={styles.itemText}>{c.text}</span>
              {c.doc && <span className={styles.itemDoc}>{c.doc}</span>}
            </li>
          ))}
        </ul>
      )}
      {error && (
        <p id={errId} className={styles.error} role="alert">
          {error.message}
          <span className={styles.errorHint}> {strings.devices.lastValid}</span>
        </p>
      )}
    </div>
  );
}
