import { Outlet, useLocation } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { RailStack } from "@/app/RailStack";
import { TabPanel } from "@/app/TabPanel";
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
  const named = SECTIONS.find((s) => s.value !== "graph" && s.value === rest[0]);
  const section = named ?? SECTIONS[rest.length > 0 ? 1 : 0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0;
  const levels: RailLevel[] = [
    {
      id: "rag",
      title: "RAG",
      href: section.to,
      span: true,
      content: (
        <TabPanel
          title="RAG"
          label="RAG sections"
          tabs={SECTIONS}
          active={section.value}
          tenant={<TenantPicker service="rag" />}
          fill={!!section.wide}
          detail={detail ? { back: section.to, backLabel: `Back to ${section.label.toLowerCase()}`, content: <Outlet /> } : undefined}
        >
          {section.page()}
        </TabPanel>
      ),
    },
  ];
  return <RailStack label="RAG" levels={levels} />;
}
