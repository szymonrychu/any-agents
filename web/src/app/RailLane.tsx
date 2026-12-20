import type { ReactNode, Ref, UIEventHandler } from "react";
import { listState } from "@/features/settings/listState";
import { RailTile } from "@/ui";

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

interface LaneQuery<T> {
  isSuccess: boolean;
  isError: boolean;
  data: readonly T[] | undefined;
  fetchStatus: "fetching" | "paused" | "idle";
  refetch: () => unknown;
}

/** The loading, error and empty states of a lane list; `children` renders the items once there are some. */
export function RailQuery<T>({ query, what, children }: { query: LaneQuery<T>; what: string; children: (items: readonly T[]) => ReactNode }) {
  const state = listState(query);
  return (
    <>
      {state === "loading" && <RailNote role="status">{`Loading ${what}.`}</RailNote>}
      {state === "error" && (
        <>
          <RailNote role="alert">{`The ${what} did not load.`}</RailNote>
          <RailTile label="Try again" icon="refresh" onClick={() => void query.refetch()} />
        </>
      )}
      {state === "empty" && <RailNote>{`No ${what} here.`}</RailNote>}
      {state === "items" && query.data && children(query.data)}
    </>
  );
}
