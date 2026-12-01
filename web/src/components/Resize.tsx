import { useCallback, useRef, useState, type CSSProperties } from "react";
import styles from "./Resize.module.css";

/** Size bounds of a resizable element, in pixels (or the unit of `unit`). */
export interface SizeBounds {
  min: number;
  max: number;
  /** Size restored by a double click. */
  initial: number;
}

const storageKey = (key: string) => `nvn.size.${key}`;

function clamp(v: number, b: SizeBounds) {
  return Math.min(b.max, Math.max(b.min, v));
}

/**
 * A size remembered in this browser (a per-viewer convenience: the page
 * works the same when storage is unavailable).
 */
export function useStoredSize(key: string, bounds: SizeBounds): [number, (v: number) => void] {
  const [size, setSize] = useState(() => {
    try {
      const v = Number(localStorage.getItem(storageKey(key)));
      return v > 0 ? clamp(v, bounds) : bounds.initial;
    } catch {
      return bounds.initial;
    }
  });
  const set = useCallback(
    (v: number) => {
      const c = clamp(v, bounds);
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
 */
export function ResizeHandle({
  label,
  side,
  value,
  bounds,
  onChange,
  unit,
}: {
  label: string;
  side: "left" | "right";
  value: number;
  bounds: SizeBounds;
  onChange: (v: number) => void;
  /** Pixels per unit of value, read when a drag starts (default 1). */
  unit?: () => number;
}) {
  const drag = useRef<{ x: number; v: number; px: number } | null>(null);
  const [active, setActive] = useState(false);
  const sign = side === "left" ? -1 : 1;
  const step = (e: { shiftKey: boolean }) => (e.shiftKey ? 64 : 16) / (unit?.() || 1);
  return (
    <div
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
        drag.current = { x: e.clientX, v: value, px: unit?.() || 1 };
        setActive(true);
      }}
      onPointerMove={(e) => {
        const d = drag.current;
        if (d) onChange(clamp(d.v + (sign * (e.clientX - d.x)) / d.px, bounds));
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
      onDoubleClick={() => onChange(bounds.initial)}
      onKeyDown={(e) => {
        let v: number | null = null;
        if (e.key === "ArrowLeft") v = value - sign * step(e);
        else if (e.key === "ArrowRight") v = value + sign * step(e);
        else if (e.key === "Home") v = bounds.min;
        else if (e.key === "End") v = bounds.max;
        if (v !== null) {
          e.preventDefault();
          onChange(clamp(v, bounds));
        }
      }}
    />
  );
}

/**
 * A side panel whose width is set with a ResizeHandle and remembered under
 * `key`: spread `style` on the panel (it sets `cssVar` for the stylesheet)
 * and render `handle` inside it (the panel must be positioned).
 */
export function useResizable(
  key: string,
  bounds: SizeBounds,
  cssVar: string,
  side: "left" | "right",
  label: string,
) {
  const [width, setWidth] = useStoredSize(key, bounds);
  return {
    style: { [cssVar]: `${width}px` } as CSSProperties,
    handle: <ResizeHandle label={label} side={side} value={width} bounds={bounds} onChange={setWidth} />,
  };
}
