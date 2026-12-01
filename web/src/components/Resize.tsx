import { useCallback, useEffect, useRef, useState, type CSSProperties } from "react";
import styles from "./Resize.module.css";

/** Size bounds of a resizable element, in pixels (or the unit of `unit`). */
export interface SizeBounds {
  min: number;
  max: number;
  /** Size restored by a double click. */
  initial: number;
}

/**
 * The room left to a resizable panel, in pixels, given the panel element:
 * the largest width it may take now. Infinity when unlimited.
 */
export type Room = (panel: HTMLElement) => number;

const storageKey = (key: string) => `nvn.size.${key}`;

function clamp(v: number, min: number, max: number) {
  return Math.min(max, Math.max(min, v));
}

/**
 * A size remembered in this browser (a per-viewer convenience: the page
 * works the same when storage is unavailable).
 */
export function useStoredSize(key: string, bounds: SizeBounds): [number, (v: number) => void] {
  const [size, setSize] = useState(() => {
    try {
      const v = Number(localStorage.getItem(storageKey(key)));
      return v > 0 ? clamp(v, bounds.min, bounds.max) : bounds.initial;
    } catch {
      return bounds.initial;
    }
  });
  const set = useCallback(
    (v: number) => {
      const c = clamp(v, bounds.min, bounds.max);
      setSize(c);
      try {
        localStorage.setItem(storageKey(key), String(Math.round(c * 100) / 100));
      } catch {
        // Storage unavailable: the size lasts for this page only.
      }
    },
    [key, bounds],
  );
  return [size, set];
}

/**
 * A vertical separator dragged with the mouse (or moved with the arrow
 * keys) to resize the element on one of its sides. `side` is where the
 * handle sits on that element: dragging away from the element enlarges it.
 * With `room`, the size never exceeds the room left to the element (its
 * parent is the resized element); `onRoom` hears that room when the handle
 * mounts and when the window is resized, so that a size saved on a larger
 * screen is shown within the current one.
 */
export function ResizeHandle({
  label,
  side,
  value,
  bounds,
  onChange,
  unit,
  room,
  onRoom,
}: {
  label: string;
  side: "left" | "right";
  value: number;
  bounds: SizeBounds;
  onChange: (v: number) => void;
  /** Pixels per unit of value, read when a drag starts (default 1). */
  unit?: () => number;
  room?: Room;
  onRoom?: (px: number) => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const drag = useRef<{ x: number; v: number; px: number; max: number } | null>(null);
  const [active, setActive] = useState(false);
  const sign = side === "left" ? -1 : 1;
  const step = (e: { shiftKey: boolean }) => (e.shiftKey ? 64 : 16) / (unit?.() || 1);
  const max = () => {
    const panel = ref.current?.parentElement;
    const r = room && panel ? room(panel) / (unit?.() || 1) : Infinity;
    return Math.max(bounds.min, Math.min(bounds.max, r));
  };
  useEffect(() => {
    const panel = ref.current?.parentElement;
    if (!room || !onRoom || !panel) return;
    const measure = () => onRoom(room(panel));
    measure();
    window.addEventListener("resize", measure);
    // The room also changes when a neighbour panel opens, closes or is
    // resized: watch the row and its children.
    const row = panel.parentElement;
    const sizes = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    const watch = () => {
      if (!sizes || !row) return;
      sizes.disconnect();
      sizes.observe(row);
      for (const el of Array.from(row.children)) sizes.observe(el);
    };
    watch();
    const children =
      typeof MutationObserver !== "undefined" && row
        ? new MutationObserver(() => {
            watch();
            measure();
          })
        : null;
    if (children && row) children.observe(row, { childList: true });
    return () => {
      window.removeEventListener("resize", measure);
      sizes?.disconnect();
      children?.disconnect();
    };
  }, [room, onRoom]);
  return (
    <div
      ref={ref}
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuemin={Math.round(bounds.min)}
      aria-valuemax={Math.round(bounds.max)}
      aria-valuenow={Math.round(value)}
      tabIndex={0}
      title={label}
      className={`${styles.handle} ${side === "left" ? styles.left : styles.right} ${active ? styles.active : ""}`}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.currentTarget.setPointerCapture?.(e.pointerId);
        drag.current = { x: e.clientX, v: value, px: unit?.() || 1, max: max() };
        setActive(true);
      }}
      onPointerMove={(e) => {
        const d = drag.current;
        if (d) onChange(clamp(d.v + (sign * (e.clientX - d.x)) / d.px, bounds.min, d.max));
      }}
      onPointerUp={(e) => {
        drag.current = null;
        setActive(false);
        e.currentTarget.releasePointerCapture?.(e.pointerId);
      }}
      onPointerCancel={() => {
        drag.current = null;
        setActive(false);
      }}
      // A mouse drag does not leave the handle focused (and highlighted);
      // Tab still reaches it for the arrow keys.
      onMouseDown={(e) => e.preventDefault()}
      onDoubleClick={() => onChange(clamp(bounds.initial, bounds.min, max()))}
      onKeyDown={(e) => {
        let v: number | null = null;
        if (e.key === "ArrowLeft") v = value - sign * step(e);
        else if (e.key === "ArrowRight") v = value + sign * step(e);
        else if (e.key === "Home") v = bounds.min;
        else if (e.key === "End") v = bounds.max;
        if (v !== null) {
          e.preventDefault();
          onChange(clamp(v, bounds.min, max()));
        }
      }}
    />
  );
}

/** Narrowest width left to the table beside resizable panels (px). */
export const minTableWidth = 360;

/**
 * Room of a panel in a row of panels around a table (the results layout):
 * the row's width less the gaps, the other resizable panels
 * (`data-resizable`) and minTableWidth for the rest. Unlimited below
 * 1024 px, where the row wraps.
 */
export const roomInRow: Room = (panel) => {
  const row = panel.parentElement;
  if (!row || window.innerWidth < 1024) return Infinity;
  const gap = parseFloat(getComputedStyle(row).columnGap) || 0;
  let others = 0;
  for (const el of Array.from(row.children)) {
    if (el !== panel && el instanceof HTMLElement && el.dataset.resizable !== undefined) {
      others += el.getBoundingClientRect().width;
    }
  }
  const width = row.clientWidth;
  return width > 0 ? width - others - minTableWidth - gap * (row.children.length - 1) : Infinity;
};

/** Room of a drawer: the window less a margin. */
export const roomInWindow: Room = () => (window.innerWidth > 0 ? window.innerWidth - 48 : Infinity);

/**
 * A side panel whose width is set with a ResizeHandle and remembered under
 * `key`: spread `props` on the panel (it sets `cssVar` for the stylesheet
 * and marks the panel for roomInRow) and render `handle` inside it (the
 * panel must be positioned). The width shown never exceeds the room left
 * by `room`, without changing the remembered width.
 */
export function useResizable(
  key: string,
  bounds: SizeBounds,
  cssVar: string,
  side: "left" | "right",
  label: string,
  room: Room = roomInRow,
) {
  const [stored, setStored] = useStoredSize(key, bounds);
  const [limit, setLimit] = useState(Infinity);
  const width = Math.max(bounds.min, Math.min(stored, limit));
  return {
    width,
    props: { style: { [cssVar]: `${width}px` } as CSSProperties, "data-resizable": "" },
    handle: (
      <ResizeHandle
        label={label}
        side={side}
        value={width}
        bounds={bounds}
        onChange={setStored}
        room={room}
        onRoom={setLimit}
      />
    ),
  };
}
