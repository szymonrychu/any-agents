import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { PaneHeader } from "@/app/PaneHeader";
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
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "search", label: "Search", to: "/rag", page: () => <SearchPage /> },
  { value: "graph", label: "Graph", to: "/rag/graph", page: () => <GraphPage /> },
  { value: "collections", label: "Collections", to: "/rag/collections", page: () => <CollectionsPage /> },
  { value: "meta", label: "Meta", to: "/rag/meta", page: () => <MetaPage /> },
  { value: "jobs", label: "Jobs", to: "/rag/jobs", page: () => <JobsPage /> },
];

export default function Rag() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const section = SECTIONS.find((s) => s.value === rest[0]) ?? SECTIONS[0]!;
  const detail = rest.length >= 2;
  const levels: RailLevel[] = [
    {
      id: "list",
      title: "RAG",
      href: section.to,
      content: (
        <div className="list-pane">
          <PaneHeader title="RAG" actions={<TenantPicker service="rag" />} />
          <Tabs label="RAG sections" tabs={SECTIONS} value={section.value} onChange={(v) => void navigate({ to: SECTIONS.find((s) => s.value === v)!.to })} />
          {section.page()}
        </div>
      ),
    },
  ];
  if (detail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="RAG" levels={levels} placeholder={<p className="type-body-large">Search the shared documents, then open a hit to read it and follow its links.</p>} />;
}
