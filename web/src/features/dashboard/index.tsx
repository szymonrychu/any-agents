import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import type { AttentionItem, Dashboard as DashboardData, Session } from "@/api";
import { GLOBAL_PROJECT, isApiError, isRealTime, useConnection, useDashboard, useMarkVisit, useProjects } from "@/api";
import { PageHeading } from "@/app/PageHeading";
import { useSentenceInBar } from "@/app/SentenceInBar";
import { usePageTitle } from "@/app/shellContext";
import { ConnectionBanner } from "@/features/agents/Connection";
import { StartAgentDialog } from "@/features/agents/StartAgentDialog";
import { LoadProblem } from "@/app/LoadProblem";
import { age, ago, plural, shapeState, stateWord } from "@/features/agents/lib/format";
import { useNow } from "@/features/agents/lib/now";
import { useDelayed } from "@/features/agents/lib/useDelayed";
import { Button, Icon, Isolate, Skeleton, StateShape, capitalize } from "@/ui";
import { Deliveries } from "@/features/webhooks/Deliveries";
import { GlobalView } from "@/features/projects/GlobalView";
import { LiveAgentsBlock } from "./LiveAgents";
import { UsageBlock } from "./Usage";
import type { Decision } from "./model";
import { orderDecisions } from "@/features/decisions/order";
import { decisionOf, headline, hrefOf, pageTitle, queueLine, summariseHealth } from "./model";
import "./dashboard.css";

function Diff({ d }: { d: NonNullable<Decision["diff"]> }) {
  return (
    <span className="dash-diff" aria-label={`${d.additions} lines added, ${d.deletions} removed`}>
      <span className="dash-diff__add">+{d.additions}</span> <span className="dash-diff__del">-{d.deletions}</span>
    </span>
  );
}

function DecisionRow({ item, now, first }: { item: AttentionItem; now: number; first: boolean }) {
  const navigate = useNavigate();
  const d = decisionOf(item, age(item.since, now), now);
  const inner = (
    <>
      <StateShape state={d.failure ? "failed" : "needs-you"} size={first ? 40 : 24} decorative />
      <span className="decision__text">
        <span className="decision__kind type-title-medium">{d.kindLabel}</span>
        <span className="decision__summary type-body-medium">
          {d.summary}
          {d.diff && (
            <>
              {" "}
              <Diff d={d.diff} />
            </>
          )}
        </span>
        <span className="decision__meta type-body-medium">{d.meta}</span>
      </span>
      {first ? (
        <span className="decision__go decision__go--filled type-label-large" aria-hidden="true">
          {d.action}
        </span>
      ) : (
        d.target && <Icon name="chevron_right" className="decision__chevron" />
      )}
    </>
  );
  if (!d.target) return <li className="decision" data-kind={item.kind} data-first={first ? "" : undefined} data-failure={d.failure ? "" : undefined}>{inner}</li>;
  const target = d.target;
  return (
    <li className="decision" data-kind={item.kind} data-first={first ? "" : undefined} data-failure={d.failure ? "" : undefined}>
      <a
        className="decision__link"
        href={hrefOf(target)}
        data-decision-id={item.id}
        onClick={(e) => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
          e.preventDefault();
          void navigate({ to: target.path, hash: target.hash, state: { from: "dashboard" } });
        }}
      >
        {!first && <span className="visually-hidden">{d.action}: </span>}
        {inner}
        {first && <span className="visually-hidden">. {d.action}</span>}
      </a>
    </li>
  );
}

function SessionRow({ s, now, unknown }: { s: Session; now: number; unknown: boolean }) {
  const navigate = useNavigate();
  const state = unknown ? "unknown" : s.state;
  return (
    <li>
      <a
        className="session-row"
        href={`/agents/${encodeURIComponent(s.id)}`}
        onClick={(e) => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
          e.preventDefault();
          void navigate({ to: "/agents/$sessionId", params: { sessionId: s.id }, state: { from: "dashboard" } });
        }}
      >
        <StateShape state={shapeState(state)} size={24} label={stateWord(state)} />
        <span className="session-row__text">
          <span className="type-body-medium session-row__title">{s.title}</span>
          <span className="type-body-medium session-row__line">{s.liveLine ?? s.agent}</span>
        </span>
        <span className="type-label-medium session-row__age">{age(s.updatedAt, now)}</span>
      </a>
    </li>
  );
}

/** One live region for "needs you": says who needs you when a new decision arrives, never each log line. */
function useNeedsYouAnnouncement(attention: readonly AttentionItem[] | undefined): string {
  const seen = useRef<Set<string> | null>(null);
  const [text, setText] = useState("");
  useEffect(() => {
    if (!attention) return;
    const ids = new Set(attention.map((a) => a.id));
    if (seen.current) {
      const fresh = attention.filter((a) => !seen.current!.has(a.id));
      if (fresh.length) setText(fresh.length === 1 ? `${fresh[0]!.agent} needs you` : `${fresh.length} things need you`);
    }
    seen.current = ids;
  }, [attention]);
  return text;
}

function SystemBlock({ data, now }: { data: DashboardData; now: number }) {
  const s = summariseHealth(data.health);
  if (data.health.length === 0) return null;
  if (s.ok) {
    return (
      <details className="dash-block dash-details">
        <summary className="type-title-small">System: all {s.total} parts work</summary>
        <ul className="dash-plain type-body-medium">
          {data.health.map((p) => (
            <li key={p.name}>{p.name}</li>
          ))}
        </ul>
      </details>
    );
  }
  return (
    <section className="dash-block" aria-labelledby="dash-system">
      <h2 id="dash-system" className="type-title-small">
        System: {plural(s.broken.length, "part")} not working
      </h2>
      <ul className="dash-plain type-body-medium">
        {s.broken.map((p) => (
          <li key={p.name}>
            <strong>{p.name}</strong>, since {ago(p.since, now).replace(" ago", "")}. {p.effect}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The sentence is the h1. */
function Sentence({ children }: { children: string }) {
  const { ref, bar } = useSentenceInBar(children);
  return (
    <div className="dash__top">
      <PageHeading ref={ref} size="headline-large" className="dashboard__sentence">
        {children}
      </PageHeading>
      {bar}
    </div>
  );
}

function LoadBlock({ data }: { data: DashboardData }) {
  const l = data.last24h;
  return (
    <>
      {data.pools.length > 0 && (
        <section aria-labelledby="dash-pools" className="dash-block">
          <h2 id="dash-pools" className="type-title-small">
            Places for agents
          </h2>
          <ul className="dash-plain type-body-medium">
            {data.pools.map((p) => (
              <li key={p.name}>
                <strong>{p.name}</strong>: {p.slotsUsed} of {p.slotsTotal} in use{p.fits ? "" : ". A session may not fit in memory here"}
                {p.note ? <>. <Isolate>{capitalize(p.note)}</Isolate></> : ""}
              </li>
            ))}
          </ul>
        </section>
      )}
      {data.quotas.length > 0 && (
        <section aria-labelledby="dash-quotas" className="dash-block">
          <h2 id="dash-quotas" className="type-title-small">
            Limits reached
          </h2>
          <ul className="dash-plain type-body-medium">
            {data.quotas.map((q) => (
              <li key={q.key}>
                {q.key}: {q.used} of {q.limit}{isRealTime(q.resetsAt) ? `, resets ${new Date(q.resetsAt).toLocaleString([], { dateStyle: "short", timeStyle: "short" })}` : ""}
              </li>
            ))}
          </ul>
        </section>
      )}
      <section aria-labelledby="dash-24h" className="dash-block">
        <h2 id="dash-24h" className="type-title-small">
          Last 24 hours
        </h2>
        <p className="type-body-medium">
          {plural(l.runsSucceeded, "run")} finished, {l.runsFailed} failed, {l.recovered} recovered. {l.deliveriesAccepted} webhook calls started work, {l.deliveriesIgnored} were ignored
          {l.quotaHits > 0 ? `. ${plural(l.quotaHits, "limit hit", "limit hits")}` : ""}.
        </p>
      </section>
    </>
  );
}

function Decisions({ attention, now }: { attention: readonly AttentionItem[]; now: number }) {
  if (attention.length === 0) return null;
  return (
    <section aria-labelledby="dash-decisions">
      <h2 id="dash-decisions" className="visually-hidden">
        What needs you, oldest first
      </h2>
      <ul className="decisions">
        {orderDecisions(attention).map((a, i) => (
          <DecisionRow key={a.id} item={a} now={now} first={i === 0} />
        ))}
      </ul>
    </section>
  );
}

function GlobalAlerts() {
  const data = useDashboard().data;
  const now = useNow();
  if (!data) return null;
  return (
    <>
      <Decisions attention={data.attention} now={now} />
      <SystemBlock data={data} now={now} />
      <section aria-labelledby="dash-ignored" className="dash-block">
        <h2 id="dash-ignored" className="type-title-small">
          Ignored webhook calls
        </h2>
        <p className="type-body-medium">{plural(data.last24h.deliveriesIgnored, "call")} ignored in the last 24 hours.</p>
        <Deliveries webhook="" now={now} />
      </section>
    </>
  );
}

function Loaded({ data, unknown }: { data: DashboardData; unknown: boolean }) {
  const now = useNow();
  const navigate = useNavigate();
  const [startOpen, setStartOpen] = useState(false);
  const total = Object.values(data.counts).reduce((a, b) => a + b, 0);
  const needYou = data.attention.length;
  const announcement = useNeedsYouAnnouncement(data.attention);
  const installationEmpty = total === 0 && needYou === 0;
  const sentence = installationEmpty && !unknown ? "No agents yet" : headline(needYou, !unknown);
  const calm = needYou === 0;
  const working = [...data.working].sort((a, b) => b.createdAt.localeCompare(a.createdAt));

  return (
    <div className="dash" data-calm={calm ? "" : undefined}>
      <div className="visually-hidden" role="status" aria-live="polite" aria-atomic="true">
        {announcement}
      </div>
      <Sentence>{sentence}</Sentence>

      {installationEmpty && !unknown ? (
        <div className="dash-empty">
          <p className="type-body-medium">Start an agent and it will show up here. What needs you comes first.</p>
          <div>
            <Button variant="filled" size="medium" onClick={() => setStartOpen(true)}>
              Start an agent
            </Button>
          </div>
        </div>
      ) : (
        <div className="dash-grid">
          <div className="dash-main">
            <Decisions attention={data.attention} now={now} />
            <LiveAgentsBlock working={data.working} attention={data.attention} />
            {working.length > 0 && (
              <section aria-labelledby="dash-working" className="dash-section">
                <h2 id="dash-working" className="type-title-large">
                  Working now ({working.length})
                </h2>
                <ul className="dash-sessions">
                  {working.map((s) => (
                    <SessionRow key={s.id} s={s} now={now} unknown={unknown} />
                  ))}
                </ul>
              </section>
            )}
            <UsageBlock />
          </div>
          <div className="dash-side">
            <section aria-labelledby="dash-queue" className="dash-block">
              <h2 id="dash-queue" className="type-title-small">
                Queue
              </h2>
              <p className="type-body-medium">
                <a
                  href="/queue"
                  onClick={(e) => {
                    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                    e.preventDefault();
                    void navigate({ to: "/queue" });
                  }}
                >
                  {queueLine(data.queue)}
                </a>
              </p>
              {data.queue.first && (
                <p className="type-body-medium dash-queue__next">
                  Next: {data.queue.first.title}
                  {data.queue.reason ? `. ${data.queue.reason}` : ""}
                </p>
              )}
            </section>
            <SystemBlock data={data} now={now} />
            <LoadBlock data={data} />
            {data.finished.sessions.length > 0 && (
              <details className="dash-block dash-details">
                <summary className="type-title-small">Finished since your last visit ({data.finished.sessions.length})</summary>
                <ul className="dash-sessions">
                  {data.finished.sessions.map((s) => (
                    <SessionRow key={s.id} s={s} now={now} unknown={unknown} />
                  ))}
                </ul>
              </details>
            )}
          </div>
        </div>
      )}
      <StartAgentDialog open={startOpen} onClose={() => setStartOpen(false)} />
    </div>
  );
}

export default function Dashboard() {
  const { chosen } = useProjects();
  return chosen === GLOBAL_PROJECT ? <GlobalView alerts={<GlobalAlerts />} /> : <ProjectDashboard />;
}

function ProjectDashboard() {
  const q = useDashboard();
  const conn = useConnection();
  const slow = useDelayed(q.isLoading);
  usePageTitle(q.data ? pageTitle(q.data.attention.length, conn.state === "live") : "Dashboard");
  const unknown = conn.state !== "live";
  const visit = useMarkVisit();
  const loaded = useRef(false);
  const hasData = q.data !== undefined;
  useEffect(() => {
    loaded.current = hasData;
  }, [hasData]);
  // Leaving the top page marks the visit, so the next one lists what finished since.
  useEffect(
    () => () => {
      if (loaded.current) visit.mutate();
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  let body;
  if (q.data) body = <Loaded data={q.data} unknown={unknown} />;
  else if (q.isError) {
    body = (
      <div className="dash">
        <Sentence>{isApiError(q.error) && q.error.code === "unauthenticated" ? "You are not signed in" : "Cannot reach the server"}</Sentence>
        <LoadProblem what="The dashboard could not be loaded" error={q.error} onRetry={() => void q.refetch()} works="Nothing is lost." />
      </div>
    );
  } else {
    body = (
      <div className="dash" aria-busy="true">
        <Sentence>Dashboard</Sentence>
        {slow && (
          <div className="dash-skeleton" aria-hidden="true">
            <Skeleton className="dash-skeleton__row" />
            <Skeleton className="dash-skeleton__row" />
            <Skeleton className="dash-skeleton__row" />
          </div>
        )}
      </div>
    );
  }
  return (
    <>
      <ConnectionBanner />
      {body}
    </>
  );
}
