import { useNavigate } from "@tanstack/react-router";
import { Fragment, useLayoutEffect, useRef } from "react";
import type { MouseEvent, ReactNode } from "react";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

export interface RailTileProps {
  /** The whole title. Never clipped: it wraps at word boundaries and its font shrinks step-wise to fit the fixed tile. */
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

/** Font-size steps tried in turn until the whole title fits the fixed tile without a word broken. */
const FIT_STEPS = [1, 0.92, 0.85, 0.78, 0.72];

/** Shrinks the title step-wise until it neither overflows the tile nor needs a word broken; only then may a word break. */
function useFit(label: string, chip: boolean) {
  const text = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const el = text.current;
    if (!el) return;
    const fit = () => {
      if (el.clientWidth === 0) return;
      const range = document.createRange();
      range.selectNodeContents(el);
      const css = getComputedStyle(el);
      el.style.overflowWrap = "normal";
      for (const step of FIT_STEPS) {
        el.style.setProperty("--fit", String(step));
        const room = el.clientWidth - parseFloat(css.paddingLeft) - parseFloat(css.paddingRight);
        if (el.scrollHeight <= el.clientHeight && range.getBoundingClientRect().width <= room + 0.5) break;
      }
      el.style.overflowWrap = "";
    };
    fit();
    document.fonts?.addEventListener("loadingdone", fit);
    const body = el.parentElement;
    const ro = body && typeof ResizeObserver !== "undefined" ? new ResizeObserver(fit) : undefined;
    if (body) ro?.observe(body);
    return () => {
      document.fonts?.removeEventListener("loadingdone", fit);
      ro?.disconnect();
    };
  }, [label, chip]);
  return text;
}

/** The title with a break opportunity after each - _ . / so a long name wraps at its separators first. */
function Title({ label }: { label: string }) {
  return label.split(/(?<=[-_./])/).map((part, i) => (
    <Fragment key={i}>
      {i > 0 && <wbr />}
      {part}
    </Fragment>
  ));
}

export function RailTile({ label, href, icon, leading, selected = false, badge, onClick, disabled, "aria-label": ariaLabel, ...aria }: RailTileProps) {
  const navigate = useNavigate();
  const text = useFit(label, Boolean(badge));
  const glyph = icon ? <Icon name={icon} filled={selected} /> : leading;
  const chip = badge ? <span className="rail-tile__badge type-label-small">{badge}</span> : null;
  const content = (
    <span className={glyph || !badge ? "rail-tile__body" : "rail-tile__body rail-tile__body--chip"}>
      {glyph ? (
        <>
          <span className="rail-tile__pill rail-tile__pill--icon">
            {glyph}
            {chip}
          </span>
          <span ref={text} className="rail-tile__label">
            <Title label={label} />
          </span>
        </>
      ) : (
        <>
          <span ref={text} className="rail-tile__pill rail-tile__pill--text">
            <Title label={label} />
          </span>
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
      <a className="rail-tile type-label-medium" href={href} aria-label={ariaLabel} aria-current={selected ? "page" : undefined} onClick={go}>
        {content}
      </a>
    );
  }
  return (
    <button type="button" disabled={disabled} aria-label={ariaLabel} {...aria} className="rail-tile type-label-medium" onClick={onClick}>
      {content}
    </button>
  );
}
