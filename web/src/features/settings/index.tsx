import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useConfigKinds } from "@/api";
import { LoadProblem } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { List, ListItem } from "@/ui";
import { KIND_BLURBS, PAGES, groupKinds, kindById, kindPath } from "./kinds";
import { ObjectsPane } from "./ObjectsPane";
import { SlowLoading } from "./SlowLoading";
import { listState } from "./listState";
import "./settings.css";

const PAGE_TITLES: Record<string, string> = { appearance: "Appearance", alerts: "Alerts", "agent-tools": "Agent tools", matrix: "Chats and requests" };

export default function Settings() {
  const { pathname } = useLocation();
  const [, seg1, seg2, seg3] = pathname.split("/").filter(Boolean).map((s) => decodeURIComponent(s));
  const kinds = useConfigKinds();
  const page = seg1 !== undefined && (PAGES as readonly string[]).includes(seg1);
  const kind = page ? undefined : kindById(kinds.data, seg1 ?? "");
  const levels: RailLevel[] = [{ id: "settings", title: "Kinds of settings", href: "/settings", content: <KindsPane active={seg1} /> }];
  if (kind) {
    levels.push({ id: kind.id, title: kind.title, href: kindPath(kind.id), content: <ObjectsPane kind={kind} selected={seg3 ? `${seg2}/${seg3}` : undefined} />, backLabel: "Back to Settings" });
  }
  if (seg3 || page) {
    levels.push({ id: "detail", title: seg3 ?? PAGE_TITLES[seg1 ?? ""] ?? seg1 ?? "", href: pathname, content: <Outlet />, backLabel: seg3 ? "Back to the list of objects" : "Back to settings" });
  }
  return <RailStack label="Settings" levels={levels} placeholder={<p className="type-body-medium">Pick a kind to see its objects.</p>} />;
}

interface PageEntry {
  to: string;
  slug: string;
  title: string;
  blurb: string;
}

const PAGE_ENTRIES: PageEntry[] = [
  { to: "/settings/alerts", slug: "alerts", title: PAGE_TITLES.alerts!, blurb: "When a message tells you that something needs you" },
  { to: "/settings/agent-tools", slug: "agent-tools", title: PAGE_TITLES["agent-tools"]!, blurb: "What agents may call in this service" },
  { to: "/settings/matrix", slug: "matrix", title: PAGE_TITLES.matrix!, blurb: "Who may talk to the agents, and what agents ask for" },
  { to: "/settings/queue", slug: "queue", title: "Queue", blurb: "What runs and waits, and why" },
  { to: "/settings/activity", slug: "activity", title: "Activity", blurb: "Who did what" },
  { to: "/settings/appearance", slug: "appearance", title: PAGE_TITLES.appearance!, blurb: "Theme, color, navigation" },
];

function KindsPane({ active }: { active: string | undefined }) {
  const navigate = useNavigate();
  const kinds = useConfigKinds();
  const groups = groupKinds(kinds.data ?? []);
  const go = (to: string) => void navigate({ to });
  return (
    <div className="list-pane">
      <PaneHeader title="Settings" />
      {listState(kinds) === "loading" && <SlowLoading what="The kinds of settings" />}
      {listState(kinds) === "error" && <LoadProblem what="The kinds of settings did not load" error={kinds.error ?? new Error("The request was dropped.")} onRetry={() => void kinds.refetch()} works="The pages above still work." />}
      <section aria-label="Pages">
        <h3 className="type-title-small objgroup__title">Every day</h3>
        <List kind="actions" label="Pages">
          {PAGE_ENTRIES.map((e) => (
            <ListItem
              key={e.slug}
              href={e.to}
              selected={e.slug === active}
              supporting={e.blurb}
              onClick={(ev) => {
                ev.preventDefault();
                go(e.to);
              }}
            >
              {e.title}
            </ListItem>
          ))}
        </List>
      </section>
      {groups.map((g) => (
        <section key={g.title} aria-label={g.title}>
          <h3 className="type-title-small objgroup__title">{g.title}</h3>
          <List kind="actions" label={g.title}>
            {g.kinds.map((k) => (
              <ListItem
                key={k.id}
                href={kindPath(k.id)}
                selected={k.id === active}
                supporting={KIND_BLURBS[k.id]}
                onClick={(ev) => {
                  ev.preventDefault();
                  go(kindPath(k.id));
                }}
              >
                {k.title}
              </ListItem>
            ))}
          </List>
        </section>
      ))}
    </div>
  );
}
