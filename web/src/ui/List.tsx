import { M3eActionList as RawM3eActionList, M3eList as RawM3eList, M3eListAction as RawM3eListAction, M3eListItem as RawM3eListItem } from "@m3e/react/list";
import type { ReactNode } from "react";
import { loose, useCaptureClick } from "./common";
import type { ClickHandler, CommonProps, ElementRef } from "./common";

const M3eActionList = loose(RawM3eActionList);
const M3eList = loose(RawM3eList);
const M3eListAction = loose(RawM3eListAction);
const M3eListItem = loose(RawM3eListItem);

/** Selected row: secondary container with a large corner. */
const SELECTED_ROW = {
  "--m3e-list-item-container-color": "var(--md-sys-color-secondary-container)",
  "--m3e-list-item-container-shape": "var(--md-sys-shape-corner-large)",
  "--m3e-list-item-label-text-color": "var(--md-sys-color-on-secondary-container)",
} as const;

export interface ListProps extends CommonProps {
  /** Use `actions` when rows are links or buttons. */
  kind?: "static" | "actions";
  label?: string;
  children: ReactNode;
  ref?: ElementRef;
}

export function List({ kind = "static", label, children, ...rest }: ListProps) {
  const Tag = kind === "actions" ? M3eActionList : M3eList;
  return (
    <Tag aria-label={label} {...rest}>
      {children}
    </Tag>
  );
}

export interface ListItemProps extends CommonProps {
  leading?: ReactNode;
  overline?: ReactNode;
  supporting?: ReactNode;
  trailing?: ReactNode;
  /** With href or onClick the row is an action. */
  href?: string;
  onClick?: ClickHandler;
  selected?: boolean;
  disabled?: boolean;
  children: ReactNode;
  ref?: ElementRef;
}

export function ListItem({ leading, overline, supporting, trailing, href, onClick, selected, children, ...rest }: ListItemProps) {
  const parts = (
    <>
      {leading && <span slot="leading">{leading}</span>}
      {overline && <span slot="overline">{overline}</span>}
      {children}
      {supporting && <span slot="supporting-text">{supporting}</span>}
      {trailing && <span slot="trailing">{trailing}</span>}
    </>
  );
  const linkRef = useCaptureClick(onClick, !!href);
  if (href || onClick) {
    return (
      <M3eListAction
        ref={linkRef}
        href={href}
        onClick={href ? undefined : onClick}
        aria-current={selected ? "true" : undefined}
        {...rest}
        style={selected ? { ...rest.style, ...SELECTED_ROW } : rest.style}
      >
        {parts}
      </M3eListAction>
    );
  }
  return <M3eListItem {...rest}>{parts}</M3eListItem>;
}
