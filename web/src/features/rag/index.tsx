import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { PaneHeader } from "@/app/PaneHeader";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { Tabs } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { CollectionsPage } from "./collections";
import { GraphPage } from "./graph";
import { JobsPage } from "./jobs";
import { MetaPage } from "./meta";
import { SearchPage } from "./search";
import "./rag.css";

interface Section {
  value: string;
  label: string;
  to: string;
  wide?: boolean;
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "search", label: "Search", to: "/rag", page: () => <SearchPage /> },
  { value: "graph", label: "Graph", to: "/rag/graph", wide: true, page: () => <GraphPage /> },
  { value: "collections", label: "Collections", to: "/rag/collections", page: () => <CollectionsPage /> },
  { value: "meta", label: "Meta", to: "/rag/meta", page: () => <MetaPage /> },
  { value: "jobs", label: "Jobs", to: "/rag/jobs", page: () => <JobsPage /> },
];

const TABS = SECTIONS.map((s) => ({ value: `area-${s.value}`, label: s.label }));

export default function Rag() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const roomy = atLeast(useBreakpoint(), "expanded");
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const section = SECTIONS.find((s) => s.value === rest[0]) ?? SECTIONS[0]!;
  const detail = rest.length >= 2;
  const inWide = !!section.wide && !detail && roomy;
  const panel = (
    <div role="tabpanel" id={`panel-area-${section.value}`} aria-labelledby={`tab-area-${section.value}`}>
      {section.page()}
    </div>
  );
  const levels: RailLevel[] = [
    {
      id: "list",
      title: "RAG",
      href: section.to,
      content: (
        <div className="list-pane">
          <PaneHeader title="RAG" actions={<TenantPicker service="rag" />} />
          <Tabs label="RAG sections" tabs={TABS} value={`area-${section.value}`} onChange={(v) => void navigate({ to: SECTIONS.find((s) => `area-${s.value}` === v)!.to })} />
          {!inWide && panel}
        </div>
      ),
    },
  ];
  if (inWide) levels.push({ id: "wide", title: section.label, href: section.to, content: <><PaneHeader title="RAG" subtitle={section.label} />{panel}</> });
  if (detail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="RAG" levels={levels} placeholder={<p className="type-body-medium">Search the shared documents, then open a hit to read it and follow its links.</p>} />;
}
