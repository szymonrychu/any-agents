import { Outlet, useLocation } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { PaneHeader } from "@/app/PaneHeader";
import { RailStack } from "@/app/RailStack";
import { SectionsPane } from "@/app/SectionsPane";
import type { RailLevel } from "@/app/RailStack";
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
  { value: "graph", label: "Graph", to: "/rag", wide: true, page: () => <GraphPage /> },
  { value: "search", label: "Search", to: "/rag/search", page: () => <SearchPage /> },
  { value: "collections", label: "Collections", to: "/rag/collections", page: () => <CollectionsPage /> },
  { value: "meta", label: "Meta", to: "/rag/meta", page: () => <MetaPage /> },
  { value: "jobs", label: "Jobs", to: "/rag/jobs", page: () => <JobsPage /> },
];

export default function Rag() {
  const { pathname } = useLocation();
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const picking = rest[0] === "sections";
  const named = SECTIONS.find((s) => s.value !== "graph" && s.value === rest[0]);
  const section = named ?? SECTIONS[rest.length > 0 ? 1 : 0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0 && !picking;
  const fill = !!section.wide;
  const levels: RailLevel[] = [
    {
      id: "sections",
      title: "RAG",
      href: "/rag/sections",
      content: <SectionsPane title="RAG" label="RAG sections" items={SECTIONS} active={section.value} tenant={<TenantPicker service="rag" />} />,
    },
  ];
  if (!picking) {
    levels.push({
      id: section.value,
      title: section.label,
      href: section.to,
      backLabel: "Back to RAG sections",
      content: (
        <div className={fill ? "list-pane list-pane--fill" : "list-pane"}>
          <PaneHeader title={section.label} />
          <div className={fill ? "panel-fill" : undefined}>{section.page()}</div>
        </div>
      ),
    });
  }
  if (detail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="RAG" levels={levels} placeholder={<p className="type-body-medium">Pick a section.</p>} />;
}
