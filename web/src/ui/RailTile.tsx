import { useNavigate } from "@tanstack/react-router";
import { useLayoutEffect, useRef, useState } from "react";
import type { CSSProperties, MouseEvent, ReactNode } from "react";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

export interface RailTileProps {
  /** The whole title. Never clipped: a long title wraps and the tile grows by whole rows. */
  label: string;
  /** A link tile. Without it the tile is a button. */
  href?: string;
  icon?: IconName;
  /** A glyph in place of an icon, for example a state shape. */
  leading?: ReactNode;
  selected?: boolean;
  badge?: ReactNode;
  /** A button tile runs it. A link tile runs it instead of navigating to `href`, for a click that needs more than the path. */
  onClick?: (e: MouseEvent) => void;
  disabled?: boolean;
  /** A longer accessible name that starts with the visible label, for example "New model config" on a "New" tile. */
  "aria-label"?: string;
  "aria-haspopup"?: "menu";
  "aria-expanded"?: boolean;
  "aria-controls"?: string;
}

/** Height in whole rows: the tile grows with its wrapped text so every lane stays on the shared row grid. */
function useRows() {
  const tile = useRef<HTMLElement>(null);
  const body = useRef<HTMLSpanElement>(null);
  const [rows, setRows] = useState(1);
  useLayoutEffect(() => {
    const t = tile.current;
    const b = body.current;
    if (!t || !b || typeof ResizeObserver === "undefined") return;
    const measure = () => {
      const row = parseFloat(getComputedStyle(t).minHeight);
      if (row > 0) setRows(Math.max(1, Math.ceil(b.offsetHeight / row - 0.02)));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(b);
    return () => ro.disconnect();
  }, []);
  return { tile, body, rows };
}

export function RailTile({ label, href, icon, leading, selected = false, badge, onClick, disabled, "aria-label": ariaLabel, ...aria }: RailTileProps) {
  const navigate = useNavigate();
  const { tile, body, rows } = useRows();
  const glyph = icon ? <Icon name={icon} filled={selected} /> : leading;
  const style = { "--rows": rows } as CSSProperties;
  const chip = badge ? <span className="rail-tile__badge type-label-small">{badge}</span> : null;
  const content = (
    <span ref={body} className="rail-tile__body">
      {glyph ? (
        <>
          <span className="rail-tile__pill rail-tile__pill--icon">
            {glyph}
            {chip}
          </span>
          <span className="rail-tile__label">{label}</span>
        </>
      ) : (
        <>
          <span className="rail-tile__pill rail-tile__pill--text">{label}</span>
          {chip}
        </>
      )}
    </span>
  );
  if (href) {
    const go = (e: MouseEvent) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
      e.preventDefault();
      if (onClick) onClick(e);
      else void navigate({ to: href });
    };
    return (
      <a ref={tile as never} className="rail-tile type-label-medium" href={href} aria-label={ariaLabel} aria-current={selected ? "page" : undefined} style={style} onClick={go}>
        {content}
      </a>
    );
  }
  return (
    <button ref={tile as never} type="button" disabled={disabled} aria-label={ariaLabel} {...aria} className="rail-tile type-label-medium" style={style} onClick={onClick}>
      {content}
    </button>
  );
}
