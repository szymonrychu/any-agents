import type { ReactNode } from "react";
import { Button, Dialog, Menu, MenuItem, RailTile } from "@/ui";

/** The Filter tile of a lane: a menu of single choices, with the number of active filters on the tile. */
export function FilterTile({ count, children }: { count: number; children: ReactNode }) {
  return (
    <Menu trigger={<RailTile label="Filter" aria-label={count > 0 ? `Filter, ${count} active` : "Filter"} icon="filter_list" badge={count > 0 ? count : undefined} />}>
      {children}
    </Menu>
  );
}

/** One choice in a Filter menu; the chosen one carries a check. */
export function FilterChoice({ on, onSelect, children }: { on: boolean; onSelect: () => void; children: ReactNode }) {
  return (
    <MenuItem icon={on ? "check" : undefined} onSelect={onSelect}>
      {children}
      {on && <span className="visually-hidden"> (on)</span>}
    </MenuItem>
  );
}

/** Text filters do not fit a menu: they live in a dialog that filters as you type. */
export function FilterDialog({ open, title, onClose, children }: { open: boolean; title: string; onClose: () => void; children: ReactNode }) {
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      actions={
        <Button variant="filled" onClick={onClose}>
          Done
        </Button>
      }
    >
      {children}
    </Dialog>
  );
}
