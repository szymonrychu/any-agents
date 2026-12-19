import { M3eBottomSheet as RawM3eBottomSheet } from "@m3e/react/bottom-sheet";
import { M3eDialog as RawM3eDialog } from "@m3e/react/dialog";
import { M3eMenu as RawM3eMenu, M3eMenuItem as RawM3eMenuItem } from "@m3e/react/menu";
import { M3eTooltip as RawM3eTooltip } from "@m3e/react/tooltip";
import { Children, cloneElement, isValidElement, useCallback, useEffect, useId, useState } from "react";
import type { ReactElement, ReactNode } from "react";
import { loose } from "./common";
import type { CommonProps, ElementRef } from "./common";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

const M3eBottomSheet = loose(RawM3eBottomSheet);
const M3eDialog = loose(RawM3eDialog);
const M3eMenu = loose(RawM3eMenu);
const M3eMenuItem = loose(RawM3eMenuItem);
const M3eTooltip = loose(RawM3eTooltip);

export interface DialogProps extends CommonProps {
  open: boolean;
  onClose: () => void;
  /** Title, also the accessible name. */
  title: string;
  /** Buttons, usually a text button and a filled one. */
  actions?: ReactNode;
  /** Alert dialogs need an explicit choice: no scrim click, no escape. */
  alert?: boolean;
  children: ReactNode;
  ref?: ElementRef;
}

let dialogFrame: CSSStyleSheet | undefined;

/** The dialog box lives in the element's shadow root, so its frame (a custom property, empty by default) is adopted there. */
function frameDialog(el: HTMLElement | null) {
  const root = el?.shadowRoot;
  if (!root || !("adoptedStyleSheets" in root)) return;
  dialogFrame ??= new CSSStyleSheet();
  dialogFrame.replaceSync(".container { border: var(--app-dialog-border, none); }");
  if (!root.adoptedStyleSheets.includes(dialogFrame)) root.adoptedStyleSheets = [...root.adoptedStyleSheets, dialogFrame];
}

export function Dialog({ open, onClose, title, actions, alert, children, ref, ...rest }: DialogProps) {
  return (
    <M3eDialog
      ref={(el: HTMLElement | null) => {
        frameDialog(el);
        if (typeof ref === "function") ref(el);
        else if (ref) ref.current = el;
      }}
      open={open}
      alert={alert}
      aria-label={title}
      closeLabel="Close"
      onClosed={() => onClose()}
      onCancel={() => onClose()}
      {...rest}
    >
      <span slot="header">{title}</span>
      {children}
      {actions && <div slot="actions">{actions}</div>}
    </M3eDialog>
  );
}

export interface BottomSheetProps extends CommonProps {
  open: boolean;
  onClose: () => void;
  title: string;
  children: ReactNode;
  ref?: ElementRef;
}

export function BottomSheet({ open, onClose, title, children, ...rest }: BottomSheetProps) {
  return (
    <M3eBottomSheet open={open} modal handle handleLabel="Resize sheet" aria-label={title} onClosed={() => onClose()} {...rest}>
      <span slot="header" className="type-title-large">
        {title}
      </span>
      {children}
    </M3eBottomSheet>
  );
}

export interface MenuItemProps extends CommonProps {
  icon?: IconName;
  href?: string;
  disabled?: boolean;
  onSelect?: () => void;
  children: ReactNode;
}

export function MenuItem({ icon, onSelect, children, ...rest }: MenuItemProps) {
  return (
    <M3eMenuItem onClick={() => onSelect?.()} {...rest}>
      {icon && <Icon slot="icon" name={icon} />}
      {children}
    </M3eMenuItem>
  );
}

export interface MenuProps extends CommonProps {
  /** The element that opens the menu, for example an IconButton. */
  trigger: ReactElement;
  children: ReactNode;
  ref?: ElementRef;
}

/**
 * The menu opens from the trigger it is given. The m3e trigger element writes its aria attributes on its parent,
 * which would be a wrapper without a role, so the menu is toggled here and the trigger carries the attributes.
 */
export function Menu({ trigger, children, ref, ...rest }: MenuProps) {
  const id = useId();
  const [open, setOpen] = useState(false);
  type MenuEl = HTMLElement & { toggle(trigger: HTMLElement): Promise<void> };
  const [node, setNode] = useState<MenuEl | null>(null);
  const setRef = useCallback(
    (n: HTMLElement | null) => {
      setNode(n as MenuEl | null);
      if (typeof ref === "function") ref(n);
      else if (ref) (ref as { current: HTMLElement | null }).current = n;
    },
    [ref],
  );
  useEffect(() => {
    if (!node) return;
    const on = (e: Event) => setOpen((e as Event & { newState?: string }).newState === "open");
    node.addEventListener("toggle", on);
    return () => node.removeEventListener("toggle", on);
  }, [node]);
  const toggle = (e: { currentTarget: HTMLElement }) => void node?.toggle(e.currentTarget);
  return (
    <>
      {cloneElement(trigger as ReactElement<Record<string, unknown>>, {
        "aria-haspopup": "menu",
        "aria-expanded": open,
        "aria-controls": id,
        onClick: toggle,
      })}
      <M3eMenu ref={setRef as never} id={id} {...rest}>
        {children}
      </M3eMenu>
    </>
  );
}

export interface TooltipProps {
  /** Plain text shown on hover and focus. Not the only name of the control. */
  text: string;
  position?: "above" | "below" | "before" | "after";
  children: ReactElement<{ id?: string }>;
}

export function Tooltip({ text, position = "below", children }: TooltipProps) {
  const auto = useId();
  const child = Children.only(children);
  const id = isValidElement(child) && child.props.id ? child.props.id : auto;
  return (
    <>
      {cloneElement(child, { id })}
      <M3eTooltip for={id} position={position}>
        {text}
      </M3eTooltip>
    </>
  );
}

