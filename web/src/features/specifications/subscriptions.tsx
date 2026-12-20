import { useCan, useEndSpecSubscription, useSpecSubscriptions } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Isolate, useSnackbar } from "@/ui";
import "./specifications.css";

const LEVEL: Record<number, string> = { 1: "watch", 2: "work", 3: "delivery" };

export function Subscriptions({ name }: { name: string }) {
  const q = useSpecSubscriptions(name);
  const can = useCan("run_create");
  const end = useEndSpecSubscription();
  const snackbar = useSnackbar();
  return (
    <QueryGate query={q} what="The subscriptions did not load">
      {(list) =>
        list.length === 0 ? (
          <p className="type-body-medium spc-muted">No agent is subscribed.</p>
        ) : (
          <ul className="spc-rows type-body-medium" data-testid="spec-subscriptions">
            {list.map((s) => (
              <li key={s.id}>
                <Isolate>{s.agent}</Isolate>
                <span className="spc-muted">{`, ${LEVEL[s.level]}, ${s.state}, session ${s.session || "none"}, ${s.lastDeliveredAt ? `delivered ${s.lastDeliveredAt}` : "nothing delivered"}`}</span>
                {s.lastError && (
                  <span className="spc-muted">
                    {", last error: "}
                    <Isolate>{s.lastError}</Isolate>
                  </span>
                )}
                {can && s.state !== "ended" && (
                  <Button variant="text" disabled={end.isPending} onClick={() => end.mutate(s.id, { onError: (e) => snackbar.show({ message: e.message }) })}>
                    End
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )
      }
    </QueryGate>
  );
}
