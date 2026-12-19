import { M3eBadge as RawM3eBadge } from "@m3e/react/badge";
import { M3eDivider as RawM3eDivider } from "@m3e/react/divider";
import { M3eCircularProgressIndicator as RawM3eCircularProgressIndicator, M3eLinearProgressIndicator as RawM3eLinearProgressIndicator } from "@m3e/react/progress-indicator";
import { M3eSkeleton as RawM3eSkeleton } from "@m3e/react/skeleton";
import type { ReactNode } from "react";
import { loose } from "./common";
import type { CommonProps, ElementRef } from "./common";
import { useEpaper } from "@/theme/useEpaper";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

const M3eBadge = loose(RawM3eBadge);
const M3eDivider = loose(RawM3eDivider);
const M3eCircularProgressIndicator = loose(RawM3eCircularProgressIndicator);
const M3eLinearProgressIndicator = loose(RawM3eLinearProgressIndicator);
const M3eSkeleton = loose(RawM3eSkeleton);

export interface SkeletonProps extends CommonProps {
  shape?: "rounded" | "circular" | "square";
  /** Sized by the parent or by className; width and height come from CSS. */
  children?: ReactNode;
  ref?: ElementRef;
}

export function Skeleton({ shape = "rounded", ...rest }: SkeletonProps) {
  return <M3eSkeleton shape={shape} animation="wave" aria-hidden {...rest} />;
}

export interface ProgressProps extends CommonProps {
  kind?: "linear" | "circular";
  /** 0 to 100. Leave out for indeterminate. */
  value?: number;
  /** Names what is loading. */
  label: string;
  ref?: ElementRef;
}

export function Progress({ kind = "linear", value, label, ...rest }: ProgressProps) {
  const epaper = useEpaper();
  const determinate = typeof value === "number";
  if (epaper && !determinate) {
    return (
      <span role="status" aria-label={label} className="type-label-large">
        Working...
      </span>
    );
  }
  if (kind === "circular") {
    return (
      <M3eCircularProgressIndicator
        indeterminate={!determinate}
        value={value}
        variant="wavy"
        role="progressbar"
        aria-label={label}
        aria-valuenow={determinate ? value : undefined}
        {...rest}
      />
    );
  }
  return (
    <M3eLinearProgressIndicator
      mode={determinate ? "determinate" : "indeterminate"}
      value={value}
      variant="flat"
      role="progressbar"
      aria-label={label}
      aria-valuenow={determinate ? value : undefined}
      {...rest}
    />
  );
}

export interface DividerProps extends CommonProps {
  inset?: boolean;
  vertical?: boolean;
}

export function Divider(props: DividerProps) {
  return <M3eDivider {...props} />;
}

export interface BadgeProps extends CommonProps {
  /** Count or short text. Leave out for a dot. */
  children?: ReactNode;
  /** Id of the element the badge sits on. */
  for?: string;
  position?: "above-after" | "above-before" | "below-before" | "below-after" | "before" | "after";
}

export function Badge({ children, position, ...rest }: BadgeProps) {
  return (
    <M3eBadge size={children ? "medium" : "small"} position={position} {...rest}>
      {children}
    </M3eBadge>
  );
}

export type BannerTone = "info" | "warning" | "error" | "needs-you" | "offline";

export interface BannerProps extends CommonProps {
  tone?: BannerTone;
  /** Short title, optional. */
  title?: string;
  /** Buttons, for example a text Button "Try now". */
  actions?: ReactNode;
  children: ReactNode;
}

const BANNER_ICON: Record<BannerTone, IconName> = {
  info: "info",
  warning: "warning",
  error: "error",
  "needs-you": "inbox",
  offline: "cloud_off",
};

/** A full-width message that stays until the cause is gone. Own component: m3e has none. */
export function Banner({ tone = "info", title, actions, children, className, ...rest }: BannerProps) {
  return (
    <div
      role={tone === "error" || tone === "offline" ? "alert" : "status"}
      className={["ui-banner", `ui-banner--${tone}`, className].filter(Boolean).join(" ")}
      {...rest}
    >
      <Icon name={BANNER_ICON[tone]} />
      <div className="ui-banner__text">
        {title && <strong className="type-title-small">{title}</strong>}
        <span className="type-body-medium">{children}</span>
      </div>
      {actions && <div className="ui-banner__actions">{actions}</div>}
    </div>
  );
}
