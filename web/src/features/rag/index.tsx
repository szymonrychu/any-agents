import { Outlet, useLocation } from "@tanstack/react-router";
import type { ReactNode } from "react";
import type { IconName } from "@/ui";
import { TabPanel } from "@/app/TabPanel";
import { ProjectGate } from "../projects/ProjectGate";
import { CollectionsLane } from "./collections";
import { GraphPage } from "./graph";
import { JobsLane } from "./jobs";
import { MetaPage } from "./meta";
import { SearchPage } from "./search";
import "./rag.css";

interface Section {
  value: string;
  label: string;
  to: string;
  icon: IconName;
  wide?: boolean;
  page?: () => ReactNode;
  list?: { title: string; hint: string; content: () => ReactNode };
}

const SECTIONS: Section[] = [
  { value: "graph", icon: "account_tree", label: "Graph", to: "/rag", wide: true, page: () => <GraphPage /> },
  { value: "search", icon: "search", label: "Search", to: "/rag/search", page: () => <SearchPage /> },
  { value: "collections", icon: "folder", label: "Collections", to: "/rag/collections", list: { title: "Collections", hint: "Pick a collection to see its documents.", content: () => <CollectionsLane /> } },
  { value: "meta", icon: "label", label: "Meta", to: "/rag/meta", page: () => <MetaPage /> },
  { value: "jobs", icon: "work_history", label: "Jobs", to: "/rag/jobs", list: { title: "Jobs", hint: "Pick a job to see its attempts.", content: () => <JobsLane /> } },
];

export default function Rag() {
  return (
    <ProjectGate title="RAG">
      <RagPanel />
    </ProjectGate>
  );
}

function RagPanel() {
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
      fill={!!section.wide}
      list={section.list && { title: section.list.title, hint: section.list.hint, content: section.list.content() }}
      detail={detail ? <Outlet /> : undefined}
    >
      {section.page?.()}
    </TabPanel>
  );
}
