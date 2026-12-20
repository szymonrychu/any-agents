import type { ReactNode } from "react";
import { GLOBAL_PROJECT, useProjects } from "@/api";
import { Page } from "@/app/Page";

export function ProjectGate({ title, children }: { title: string; children: ReactNode }) {
  const { chosen } = useProjects();
  if (chosen !== GLOBAL_PROJECT) return children;
  return (
    <Page title={title}>
      <p className="type-body-large">Pick a project to see {title}. Global has no content of its own here.</p>
    </Page>
  );
}
