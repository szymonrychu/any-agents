import { Outlet, useLocation } from "@tanstack/react-router";
import type { ReactNode } from "react";
import type { IconName } from "@/ui";
import { TabPanel } from "@/app/TabPanel";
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
  icon: IconName;
  wide?: boolean;
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "graph", icon: "account_tree", label: "Graph", to: "/rag", wide: true, page: () => <GraphPage /> },
  { value: "search", icon: "search", label: "Search", to: "/rag/search", page: () => <SearchPage /> },
  { value: "collections", icon: "folder", label: "Collections", to: "/rag/collections", page: () => <CollectionsPage /> },
  { value: "meta", icon: "label", label: "Meta", to: "/rag/meta", page: () => <MetaPage /> },
  { value: "jobs", icon: "work_history", label: "Jobs", to: "/rag/jobs", page: () => <JobsPage /> },
];

export default function Rag() {
  const { pathname } = useLocation();
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const named = SECTIONS.find((s) => s.value !== "graph" && s.value === rest[0]);
  const section = named ?? SECTIONS[rest.length > 0 ? 1 : 0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0;
  return (
    <TabPanel
      title="RAG"
      label="RAG sections"
      tabs={SECTIONS}
      active={section.value}
      tenant={<TenantPicker service="rag" />}
      fill={!!section.wide}
      detail={detail ? <Outlet /> : undefined}
    >
      {section.page()}
    </TabPanel>
  );
}
