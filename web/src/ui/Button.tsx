import { M3eButton as RawM3eButton } from "@m3e/react/button";
import { M3eButtonGroup as RawM3eButtonGroup } from "@m3e/react/button-group";
import { M3eFab as RawM3eFab } from "@m3e/react/fab";
import { M3eIconButton as RawM3eIconButton } from "@m3e/react/icon-button";
import type { ReactNode } from "react";
import { loose, useCaptureClick } from "./common";
import type { ClickHandler, CommonProps, ElementRef } from "./common";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

const M3eButton = loose(RawM3eButton);
const M3eButtonGroup = loose(RawM3eButtonGroup);
const M3eFab = loose(RawM3eFab);
const M3eIconButton = loose(RawM3eIconButton);

export type ButtonVariant = "filled" | "tonal" | "outlined" | "text" | "elevated";
export type ButtonSize = "extra-small" | "small" | "medium" | "large" | "extra-large";

interface ActionProps extends CommonProps {
  disabled?: boolean;
  /** Keeps the button focusable while disabled so its reason can be read. */
  disabledInteractive?: boolean;
  href?: string;
  target?: "_blank" | "_self";
  rel?: string;
  type?: "button" | "submit" | "reset";
  onClick?: ClickHandler;
}

export interface ButtonProps extends ActionProps {
  variant?: ButtonVariant;
  size?: ButtonSize;
  icon?: IconName;
  trailingIcon?: IconName;
  /** Toggle buttons keep a selected state; use inside ButtonGroup. */
  toggle?: boolean;
  selected?: boolean;
  shape?: "rounded" | "square";
  children?: ReactNode;
  ref?: ElementRef;
}

export function Button({
  variant = "filled",
  size = "small",
  icon,
  trailingIcon,
  disabledInteractive,
  children,
  ref,
  onClick,
  ...rest
}: ButtonProps) {
  const linkRef = useCaptureClick(onClick, !!rest.href);
  return (
    <M3eButton
      ref={rest.href ? linkRef : ref}
      onClick={rest.href ? undefined : onClick}
      variant={variant}
      size={size}
      disabledInteractive={rest.disabled ? disabledInteractive : undefined}
      type={rest.type ?? "button"}
      {...rest}
    >
      {icon && <Icon slot="icon" name={icon} />}
      {children}
      {trailingIcon && <Icon slot="trailing-icon" name={trailingIcon} />}
    </M3eButton>
  );
}

export interface IconButtonProps extends ActionProps {
  icon: IconName;
  /** Required: icon buttons have no visible text. */
  label: string;
  selectedIcon?: IconName;
  variant?: "standard" | "filled" | "tonal" | "outlined";
  size?: ButtonSize;
  toggle?: boolean;
  selected?: boolean;
  ref?: ElementRef;
}

export function IconButton({ icon, selectedIcon, label, variant = "standard", size = "small", "aria-expanded": expanded, ...rest }: IconButtonProps) {
  return (
    <M3eIconButton
      variant={variant}
      size={size}
      aria-label={label}
      aria-expanded={expanded === undefined ? undefined : expanded ? "true" : "false"}
      type={rest.type ?? "button"}
      {...rest}
    >
      <Icon name={icon} />
      {selectedIcon && <Icon slot="selected" name={selectedIcon} filled />}
    </M3eIconButton>
  );
}

export interface FabProps extends ActionProps {
  icon: IconName;
  /** Visible text makes it an extended FAB. */
  label: string;
  extended?: boolean;
  size?: "small" | "medium" | "large";
  variant?: "primary-container" | "primary" | "secondary-container" | "surface";
  ref?: ElementRef;
}

export function Fab({ icon, label, extended, size = "medium", variant = "primary-container", ...rest }: FabProps) {
  return (
    <M3eFab variant={variant} size={size} extended={extended} aria-label={extended ? undefined : label} type={rest.type ?? "button"} {...rest}>
      <Icon name={icon} />
      {extended && <span slot="label">{label}</span>}
    </M3eFab>
  );
}

export interface ButtonGroupProps extends CommonProps {
  /** Connected is the Material 3 Expressive replacement for the segmented button. */
  variant?: "standard" | "connected";
  size?: ButtonSize;
  multi?: boolean;
  /** Names the group for assistive technology. */
  label: string;
  children: ReactNode;
  ref?: ElementRef;
}

export function ButtonGroup({ variant = "connected", size = "small", label, children, ...rest }: ButtonGroupProps) {
  return (
    <M3eButtonGroup variant={variant} size={size} role="group" aria-label={label} {...rest}>
      {children}
    </M3eButtonGroup>
  );
}
