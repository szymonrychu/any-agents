import { useNavigate } from "@tanstack/react-router";
import type { Session } from "@/api";
import { Icon, StateShape } from "@/ui";
import { CodeBlock } from "./CodeBlock";
import { Markdown } from "./Markdown";
import { clock, duration, shapeState, startedByText, stateChangeText, stateWord } from "./lib/format";
import type { ToolCallItem, TranscriptRow } from "./lib/transcript";
import { callLabel, deliveryNote, helperLabel, inputText, summariseCalls } from "./lib/transcript";

export interface RowContext {
  now: number;
  agent: string;
  /** live state of other sessions, by id, so child rows are not stale */
  sessions: ReadonlyMap<string, Session>;
  unknown: boolean;
  /** names of the helpers inside the session, by id */
  subagents: ReadonlyMap<string, string>;
  openRuns: ReadonlySet<string>;
  openCalls: ReadonlySet<string>;
  toggleRun: (id: string) => void;
  toggleCall: (id: string) => void;
}

function Who({ name, at }: { name: string; at: string }) {
  return (
    <div className="trow__who type-label-large">
      <span>{name}</span>
      <time dateTime={at} className="type-label-medium">
        {clock(at)}
      </time>
    </div>
  );
}

export function Call({ call, now, open, onToggle }: { call: ToolCallItem; now: number; open: boolean; onToggle: () => void }) {
  const end = call.endedAt ? Date.parse(call.endedAt) : now;
  const ms = Math.max(0, end - Date.parse(call.startedAt));
  const bodyId = `call-${call.id}`;
  return (
    <li className="call" data-call-state={call.state}>
      <button type="button" className="call__head" aria-expanded={open} aria-controls={bodyId} onClick={onToggle}>
        <Icon name={open ? "expand_more" : "chevron_right"} />
        <StateShape state={shapeState(call.state === "running" ? "working" : call.state)} size={20} decorative />
        <span className="call__label type-body-medium">{callLabel(call)}</span>
        <span className="call__meta type-label-medium">
          {call.state === "failed" ? "Failed" : call.state === "stopped" ? "Stopped" : call.state === "running" ? "Running" : duration(ms)}
        </span>
      </button>
      {open && (
        <div id={bodyId} className="call__body">
          <CodeBlock label="Input" text={inputText(call.input)} />
          {call.output !== null ? <CodeBlock label="Output" text={call.output || "(no output)"} /> : <p className="type-body-small">No output yet.</p>}
          {call.truncated && <p className="type-body-small">The output is cut short.</p>}
        </div>
      )}
    </li>
  );
}

export function RowView({ row, ctx }: { row: TranscriptRow; ctx: RowContext }) {
  const navigate = useNavigate();
  switch (row.kind) {
    case "message": {
      const it = row.item;
      if (it.kind === "person_message") {
        const note = deliveryNote(it.delivery);
        return (
          <div className="trow trow--person">
            <Who name={it.actor.kind === "person" ? "You" : startedByText(it.actor)} at={it.at} />
            <p className="trow__bubble type-body-medium">{it.text}</p>
            {note && <p className="trow__note type-label-medium">{note}</p>}
          </div>
        );
      }
      return (
        <div className="trow trow--agent" aria-busy={it.streaming || undefined}>
          <Who name={ctx.agent} at={it.at} />
          <Markdown text={it.text} streaming={it.streaming} />
          {it.truncated && <p className="trow__note type-label-medium">This text is cut short.</p>}
        </div>
      );
    }
    case "tools": {
      const open = ctx.openRuns.has(row.id);
      const bodyId = `run-${row.id}`;
      return (
        <div className="trow trow--tools">
          <button type="button" className="run__head" aria-expanded={open} aria-controls={bodyId} onClick={() => ctx.toggleRun(row.id)}>
            <Icon name={open ? "expand_more" : "chevron_right"} />
            <span className="type-body-medium">{summariseCalls(row.calls, ctx.now)}</span>
          </button>
          {open && (
            <ul id={bodyId} className="run__calls">
              {row.calls.map((c) => (
                <Call key={c.id} call={c} now={ctx.now} open={ctx.openCalls.has(c.id)} onToggle={() => ctx.toggleCall(c.id)} />
              ))}
            </ul>
          )}
        </div>
      );
    }
    case "helper":
      return (
        <div className="trow trow--helper type-body-medium">
          <Icon name="account_tree" />
          <span>
            Helper: {helperLabel(row.call)}, {row.call.state === "running" ? "working" : row.call.state === "failed" ? "failed" : row.call.state === "stopped" ? "stopped" : "done"}
          </span>
        </div>
      );
    case "child": {
      const live = ctx.sessions.get(row.item.childSessionId);
      const state = ctx.unknown ? "unknown" : (live?.state ?? row.item.childState);
      return (
        <div className="trow trow--child">
          <a
            className="child-link"
            href={`/agents/${encodeURIComponent(row.item.childSessionId)}`}
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
              e.preventDefault();
              void navigate({ to: "/agents/$sessionId", params: { sessionId: row.item.childSessionId } });
            }}
          >
            <StateShape state={shapeState(state)} size={24} decorative />
            <span className="child-link__text">
              <span className="type-body-medium">{live?.title ?? row.item.title}</span>
              <span className="type-body-small">
                Child agent, {stateWord(state).toLowerCase()}
              </span>
            </span>
            <Icon name="chevron_right" />
          </a>
        </div>
      );
    }
    case "question":
      return (
        <div className="trow trow--event type-body-medium">
          <Icon name="help" />
          <span>
            {ctx.agent} asked: {row.item.questions.map((q) => q.question).join(" ")}
            {row.item.answered && <strong> You answered.</strong>}
          </span>
        </div>
      );
    case "thought": {
      const open = ctx.openCalls.has(row.id);
      return (
        <div className="trow trow--thought">
          <button type="button" className="run__head" aria-expanded={open} onClick={() => ctx.toggleCall(row.id)}>
            <Icon name={open ? "expand_more" : "chevron_right"} />
            <span className="type-body-medium">Thinking</span>
          </button>
          {open && <p className="type-body-medium trow__thought">{row.item.text}</p>}
        </div>
      );
    }
    case "status":
      return <p className="trow trow--state type-label-medium">{row.item.text}</p>;
    case "subagent": {
      const open = ctx.openRuns.has(row.id);
      const name = ctx.subagents.get(row.subagentId) ?? "Helper";
      const bodyId = `sub-${row.id}`;
      return (
        <div className="trow trow--tools">
          <button type="button" className="run__head" aria-expanded={open} aria-controls={bodyId} onClick={() => ctx.toggleRun(row.id)}>
            <Icon name={open ? "expand_more" : "chevron_right"} />
            <span className="type-body-medium">Helper {name}, {row.rows.length} {row.rows.length === 1 ? "step" : "steps"}</span>
          </button>
          {open && (
            <div id={bodyId} className="trow__nested">
              {row.rows.map((r) => (
                <RowView key={r.id} row={r} ctx={ctx} />
              ))}
            </div>
          )}
        </div>
      );
    }
    case "approval": {
      const it = row.item;
      return (
        <div className="trow trow--event type-body-medium">
          <Icon name="lock" />
          <span>
            {ctx.agent} asked to use {it.tools.map((t) => t.name).join(", ") || "a tool"}.
            {it.decision && <strong> {it.decision.approved ? "You allowed it." : `You refused it${it.decision.note ? `: ${it.decision.note}` : "."}`}</strong>}
          </span>
        </div>
      );
    }
    case "error":
      return (
        <div className="trow trow--error type-body-medium" role="group" aria-label="Error" tabIndex={-1} data-row-id={row.id}>
          <Icon name="error" />
          <span>{row.item.message}</span>
        </div>
      );
    case "state": {
      const it = row.item;
      return (
        <p className="trow trow--state type-label-medium">
          {stateChangeText(it.from, it.to, it.actor, it.at)}
        </p>
      );
    }
    default:
      return (
        <p className="trow trow--state type-label-medium">This version of the console cannot show one entry here.</p>
      );
  }
}
