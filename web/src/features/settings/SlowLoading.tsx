import { useDelayed } from "@/features/agents/lib/useDelayed";
import { Skeleton } from "@/ui";

/** Rows while a list has no answer yet; after three seconds it says so. */
export function SlowLoading({ what }: { what: string }) {
  const slow = useDelayed(true, 3000);
  return (
    <div role="status" aria-label={`${what} is loading`} className="objgroup__skeleton">
      <Skeleton className="objgroup__sk" />
      <Skeleton className="objgroup__sk" />
      <Skeleton className="objgroup__sk" />
      {slow && <p className="type-body-medium">This takes longer than usual.</p>}
    </div>
  );
}
