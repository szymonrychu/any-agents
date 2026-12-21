import { useState } from "react";
import type { TranscriptItem } from "@/api";
import { Button } from "@/ui";
import { Call } from "./TranscriptRows";
import type { ToolCallItem } from "./lib/transcript";

interface Props {
  items: readonly TranscriptItem[];
  hasOlder: boolean;
  loadOlder: () => void;
  now: number;
}

export function ToolLog({ items, hasOlder, loadOlder, now }: Props) {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const calls = items.filter((i): i is ToolCallItem => i.kind === "tool_call");
  const toggle = (id: string) =>
    setOpen((cur) => {
      const next = new Set(cur);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  return (
    <aside className="session__side" aria-label="Tool calls">
      <h2 className="type-title-small">Tool calls</h2>
      {hasOlder && (
        <Button variant="text" onClick={loadOlder}>
          Show older
        </Button>
      )}
      {calls.length === 0 ? (
        <p className="type-body-medium">No tool calls yet.</p>
      ) : (
        <ul className="run__calls">
          {calls.map((c) => (
            <Call key={c.id} call={c} now={now} open={open.has(c.id)} onToggle={() => toggle(c.id)} />
          ))}
        </ul>
      )}
    </aside>
  );
}
