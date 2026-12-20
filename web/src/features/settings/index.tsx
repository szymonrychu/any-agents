import { Outlet, useLocation } from "@tanstack/react-router";
import { Fragment } from "react";
import { useConfigKinds } from "@/api";
import { LoadProblem } from "@/app/LoadProblem";
import { RailDivider } from "@/app/RailLane";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { RailTile } from "@/ui";
import { FALLBACK_ICON, KIND_ICONS, PAGES, PAGE_ICONS, SECRETS, groupKinds, kindById, kindPath } from "./kinds";
import { ObjectsPane } from "./ObjectsPane";
import { SlowLoading } from "./SlowLoading";
import { listState } from "./listState";
import "./settings.css";

const PAGE_TITLES: Record<string, string> = { appearance: "Appearance", alerts: "Alerts", "agent-tools": "Agent tools", projects: "Projects", matrix: "Chats and requests" };

export default function Settings() {
  const { pathname } = useLocation();
  const [, seg1, seg2, seg3] = pathname.split("/").filter(Boolean).map((s) => decodeURIComponent(s));
  const kinds = useConfigKinds();
  const page = seg1 !== undefined && (PAGES as readonly string[]).includes(seg1);
  const kind = page ? undefined : kindById(kinds.data, seg1 ?? "");
  const levels: RailLevel[] = [{ id: "settings", kind: "lane", title: "Kinds of settings", href: "/settings", content: <KindsPane active={seg1} /> }];
  const secrets = kind?.id === SECRETS;
  if (kind && !secrets) {
    levels.push({ id: kind.id, kind: "lane", title: kind.title, href: kindPath(kind.id), content: <ObjectsPane kind={kind} selected={seg3 ? `${seg2}/${seg3}` : undefined} /> });
  }
  if (seg3 || page || secrets) {
    levels.push({ id: "detail", kind: "detail", title: seg3 ?? PAGE_TITLES[seg1 ?? ""] ?? kind?.title ?? seg1 ?? "", href: pathname, content: <Outlet /> });
  }
  return <RailStack label="Settings" levels={levels} placeholder={<p className="type-body-medium">{kind ? "Pick one to see it." : "Pick a kind to see its objects."}</p>} />;
}

interface PageEntry {
  to: string;
  slug: string;
  title: string;
}

const PAGE_ENTRIES: PageEntry[] = [
  { to: "/settings/alerts", slug: "alerts", title: PAGE_TITLES.alerts! },
  { to: "/settings/agent-tools", slug: "agent-tools", title: PAGE_TITLES["agent-tools"]! },
  { to: "/settings/projects", slug: "projects", title: PAGE_TITLES.projects! },
  { to: "/settings/matrix", slug: "matrix", title: PAGE_TITLES.matrix! },
  { to: "/settings/queue", slug: "queue", title: "Queue" },
  { to: "/settings/activity", slug: "activity", title: "Activity" },
  { to: "/settings/appearance", slug: "appearance", title: PAGE_TITLES.appearance! },
];

function KindsPane({ active }: { active: string | undefined }) {
  const kinds = useConfigKinds();
  const groups = groupKinds(kinds.data ?? []);
  return (
    <>
      {listState(kinds) === "loading" && <SlowLoading what="The kinds of settings" />}
      {listState(kinds) === "error" && <LoadProblem what="The kinds of settings did not load" error={kinds.error ?? new Error("The request was dropped.")} onRetry={() => void kinds.refetch()} works="The pages above still work." />}
      {PAGE_ENTRIES.map((e) => (
        <RailTile key={e.slug} href={e.to} label={e.title} icon={PAGE_ICONS[e.slug] ?? FALLBACK_ICON} selected={e.slug === active} />
      ))}
      {groups.map((g) => (
        <Fragment key={g.title}>
          <RailDivider />
          {g.kinds.map((k) => (
            <RailTile key={k.id} href={kindPath(k.id)} label={k.title} icon={KIND_ICONS[k.id] ?? FALLBACK_ICON} selected={k.id === active} />
          ))}
        </Fragment>
      ))}
    </>
  );
}
