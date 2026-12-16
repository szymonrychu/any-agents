import { M3eAssistChip as RawM3eAssistChip, M3eChipSet as RawM3eChipSet, M3eFilterChip as RawM3eFilterChip, M3eFilterChipSet as RawM3eFilterChipSet } from "@m3e/react/chips";
import type { ReactNode } from "react";
import { loose } from "./common";
import type { ClickHandler, CommonProps, ElementRef } from "./common";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

const M3eAssistChip = loose(RawM3eAssistChip);
const M3eChipSet = loose(RawM3eChipSet);
const M3eFilterChip = loose(RawM3eFilterChip);
const M3eFilterChipSet = loose(RawM3eFilterChipSet);

export interface FilterChipProps extends CommonProps {
  selected?: boolean;
  onSelectedChange?: (selected: boolean) => void;
  disabled?: boolean;
  icon?: IconName;
  children: ReactNode;
  ref?: ElementRef;
}

/** A chip that filters. Controlled: the parent owns `selected`. */
export function FilterChip({ selected, onSelectedChange, icon, children, ...rest }: FilterChipProps) {
  return (
    <M3eFilterChip
      selected={selected}
      onClick={() => onSelectedChange?.(!selected)}
      {...rest}
    >
      {icon && <Icon slot="icon" name={icon} />}
      {children}
    </M3eFilterChip>
  );
}

export interface AssistChipProps extends CommonProps {
  icon?: IconName;
  href?: string;
  disabled?: boolean;
  onClick?: ClickHandler;
  children: ReactNode;
  ref?: ElementRef;
}

export function AssistChip({ icon, children, ...rest }: AssistChipProps) {
  return (
    <M3eAssistChip {...rest}>
      {icon && <Icon slot="icon" name={icon} />}
      {children}
    </M3eAssistChip>
  );
}

export interface ChipSetProps extends CommonProps {
  /** Names the set of chips for assistive technology. */
  label: string;
  children: ReactNode;
}

export function ChipSet({ label, children, ...rest }: ChipSetProps) {
  return (
    <M3eChipSet role="group" aria-label={label} {...rest}>
      {children}
    </M3eChipSet>
  );
}

/** A set of filter chips of which several can be on at once (they are toggle buttons, not radios). */
export function FilterChipSet({ label, children, ...rest }: ChipSetProps) {
  return (
    <M3eFilterChipSet
      multi
      aria-label={label}
      // The element states an orientation that its group role does not allow; the chips read as a row anyway.
      ref={(el: { updateComplete?: Promise<unknown>; removeAttribute(n: string): void } | null) => {
        void el?.updateComplete?.then(() => el.removeAttribute("aria-orientation"));
      }}
      {...rest}
    >
      {children}
    </M3eFilterChipSet>
  );
}
