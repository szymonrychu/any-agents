import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useConfigKinds } from "@/api";
import { ListDetail } from "@/app/ListDetail";
import { PaneHeader } from "@/app/PaneHeader";
import { List, ListItem } from "@/ui";
import { PAGES, groupKinds, kindById, kindPath, singular } from "./kinds";
import { ObjectsPane } from "./ObjectsPane";
import "./settings.css";

const PAGE_TITLES: Record<string, string> = { appearance: "Appearance", alerts: "Alerts", matrix: "Chats and requests" };

export default function Settings() {
  const { pathname } = useLocation();
  const [, seg1, seg2, seg3] = pathname.split("/").filter(Boolean).map((s) => decodeURIComponent(s));
  const kinds = useConfigKinds();
  const page = seg1 !== undefined && (PAGES as readonly string[]).includes(seg1);
  const kind = page ? undefined : kindById(kinds.data, seg1 ?? "");
  const selected = Boolean(seg3) || page;
  const backTo = seg3 && seg1 ? kindPath(seg1) : "/settings";
  return (
    <ListDetail
      hasSelection={selected}
      backTo={backTo}
      backLabel={seg3 ? "Back to the list of objects" : "Back to settings"}
      listLabel={kind ? kind.title : "Kinds of settings"}
      placeholder={<p className="type-body-large">{kind ? `Pick one of the ${kind.title.toLowerCase()} to edit it.` : "Pick a kind to see its objects."}</p>}
      detail={<Outlet />}
      list={kind ? <ObjectsPane kind={kind} selected={seg3 ? `${seg2}/${seg3}` : undefined} /> : <KindsPane active={seg1} />}
    />
  );
}

interface PageEntry {
  to: string;
  slug: string;
  title: string;
  blurb: string;
}

const PAGE_ENTRIES: PageEntry[] = [
  { to: "/settings/matrix", slug: "matrix", title: PAGE_TITLES.matrix!, blurb: "Who may talk to the agents over Matrix, and what agents ask for" },
  { to: "/settings/alerts", slug: "alerts", title: PAGE_TITLES.alerts!, blurb: "When a message tells you that something needs you" },
  { to: "/queue", slug: "queue", title: "Queue", blurb: "What runs and waits, and why" },
  { to: "/activity", slug: "activity", title: "Activity", blurb: "Who did what" },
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
      {kinds.isError && <p className="type-body-medium objgroup__error">Could not load the kinds. {kinds.error.message}</p>}
      {groups.map((g) => (
        <section key={g.title} aria-label={g.title}>
          <h3 className="type-title-small objgroup__title">{g.title}</h3>
          <List kind="actions" label={g.title}>
            {g.kinds.map((k) => (
              <ListItem
                key={k.id}
                href={kindPath(k.id)}
                selected={k.id === active}
                supporting={k.id === "secrets" ? "Names and keys only, never values" : singular(k)}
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
      <section aria-label="Pages">
        <h3 className="type-title-small objgroup__title">This service</h3>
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
    </div>
  );
}
