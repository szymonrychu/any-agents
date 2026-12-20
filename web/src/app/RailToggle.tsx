import type { ReactNode } from "react";
import { IconButton, Tooltip } from "@/ui";

export interface RailToggleProps {
  name: string;
  expanded: boolean;
  controls: string;
  shortcut: string;
  onToggle: () => void;
}

export function RailToggle({ name, expanded, controls, shortcut, onToggle }: RailToggleProps) {
  const text = expanded ? `Fold ${name}` : `Show ${name}`;
  return (
    <Tooltip text={text} position="below">
      <IconButton
        icon={expanded ? "menu_open" : "menu"}
        label={text}
        aria-expanded={expanded}
        aria-controls={controls}
        aria-keyshortcuts={shortcut}
        className="rail-toggle"
        onClick={onToggle}
      />
    </Tooltip>
  );
}

export interface FoldedRailProps extends RailToggleProps {
  children?: ReactNode;
}

export function FoldedRail({ children, ...toggle }: FoldedRailProps) {
  return (
    <section className="rail-stack__rail" aria-label={toggle.name} data-expanded={toggle.expanded ? "" : undefined}>
      <RailToggle {...toggle} />
      {!toggle.expanded && <span className="rail-stack__rail-title type-label-medium">{toggle.name}</span>}
      {children}
    </section>
  );
}
