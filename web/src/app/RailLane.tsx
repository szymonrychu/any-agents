import type { ReactNode, Ref, UIEventHandler } from "react";

export interface RailLaneProps {
  /** Names the navigation landmark. */
  title: string;
  /** The hamburger, in the header of the innermost lane. Every lane keeps the header so tiles share one top edge. */
  header?: ReactNode;
  id?: string;
  hidden?: boolean;
  bodyRef?: Ref<HTMLDivElement>;
  onScroll?: UIEventHandler<HTMLDivElement>;
  children: ReactNode;
}

/** One fixed-width lane of tiles. */
export function RailLane({ title, header, id, hidden, bodyRef, onScroll, children }: RailLaneProps) {
  return (
    <nav id={id} className="rail-lane" aria-label={title} hidden={hidden}>
      <div className="rail-lane__header">{header}</div>
      <div ref={bodyRef} className="rail-lane__tiles" onScroll={onScroll}>
        {children}
      </div>
    </nav>
  );
}

/** Loading, error and empty text inside a lane. */
export function RailNote({ children, role }: { children: ReactNode; role?: "alert" | "status" }) {
  return (
    <p role={role} className="rail-lane__note type-label-small">
      {children}
    </p>
  );
}

export function RailDivider() {
  return <hr className="rail-divider" />;
}
