import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { ListDetail } from "@/app/ListDetail";
import { PaneHeader } from "@/app/PaneHeader";
import { useConfigKinds } from "@/api";
import { List, ListItem } from "@/ui";
import { KIND_ENTRIES, entryForSlug, listSlug, pluralize } from "./kinds";
import { ObjectsPane } from "./ObjectsPane";
import "./settings.css";

export default function Settings() {
  const { pathname } = useLocation();
  const [, seg1, seg2] = pathname.split("/").filter(Boolean).map((s) => decodeURIComponent(s));
  const entry = entryForSlug(seg1);
  const listing = entry && !entry.special ? entry : undefined;
  const selected = Boolean(seg2) || Boolean(entry?.special);
  const backTo = seg2 && seg1 ? `/settings/${listSlug(seg1)}` : "/settings";
  return (
    <ListDetail
      hasSelection={selected}
      backTo={backTo}
      backLabel={seg2 ? "Back to the list of objects" : "Back to settings"}
      listLabel={listing ? `${listing.title}` : "Kinds of settings"}
      placeholder={<p className="type-body-large">{listing ? `Pick one of the ${listing.title.toLowerCase()} to edit it.` : "Pick a kind to see its objects."}</p>}
      detail={<Outlet />}
      list={listing ? <ObjectsPane entry={listing} selected={seg2} /> : <KindsPane active={seg1} />}
    />
  );
}

function KindsPane({ active }: { active: string | undefined }) {
  const navigate = useNavigate();
  const kinds = useConfigKinds();
  const count = (kind: string | null): number | undefined => kinds.data?.find((k) => k.kind === kind)?.objectCount;
  return (
    <div className="list-pane">
      <PaneHeader title="Settings" />
      <List kind="actions" label="Kinds of settings">
        {KIND_ENTRIES.map((e) => {
          const n = e.slug === "agent-templates" ? (count("AgentTemplate") ?? 0) + (count("Agent") ?? 0) : count(e.kind);
          return (
            <ListItem
              key={e.slug}
              href={`/settings/${e.slug}`}
              selected={e.slug === active || (e.slug === "agent-templates" && active === "agents")}
              supporting={e.blurb}
              trailing={n !== undefined ? <span className="type-label-large">{pluralize(n, "object")}</span> : undefined}
              onClick={(ev) => {
                ev.preventDefault();
                void navigate({ to: `/settings/${e.slug}` });
              }}
            >
              {e.title}
            </ListItem>
          );
        })}
      </List>
    </div>
  );
}
