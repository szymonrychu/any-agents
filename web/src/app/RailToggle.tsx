import { IconButton, Tooltip } from "@/ui";

export const MAIN_RAIL_ID = "main-rail";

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
