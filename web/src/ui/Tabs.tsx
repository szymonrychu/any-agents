import type { ReactNode } from "react";
import { M3eTab as RawM3eTab, M3eTabs as RawM3eTabs } from "@m3e/react/tabs";
import { loose } from "./common";
import type { CommonProps, ElementRef } from "./common";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

const M3eTab = loose(RawM3eTab);
const M3eTabs = loose(RawM3eTabs);

export interface TabItem {
  value: string;
  label: ReactNode;
  icon?: IconName;
  disabled?: boolean;
}

export interface TabsProps extends CommonProps {
  tabs: readonly TabItem[];
  value: string;
  onChange: (value: string) => void;
  variant?: "primary" | "secondary";
  /** Names the tab list. */
  label: string;
  /** Joins the tab and panel ids as "tab-<idPrefix>-<value>", for a second tab list whose values may repeat another's. */
  idPrefix?: string;
  ref?: ElementRef;
}

/** Tab headers only. The parent renders the panel for `value` with role="tabpanel". */
export function Tabs({ tabs, value, onChange, variant = "primary", label, idPrefix, ...rest }: TabsProps) {
  const key = (v: string) => (idPrefix ? `${idPrefix}-${v}` : v);
  return (
    <M3eTabs variant={variant} aria-label={label} {...rest}>
      {tabs.map((t) => (
        <M3eTab
          key={t.value}
          selected={t.value === value}
          disabled={t.disabled}
          id={`tab-${key(t.value)}`}
          aria-controls={`panel-${key(t.value)}`}
          onChange={() => onChange(t.value)}
        >
          {t.icon && <Icon slot="icon" name={t.icon} />}
          {t.label}
        </M3eTab>
      ))}
    </M3eTabs>
  );
}
