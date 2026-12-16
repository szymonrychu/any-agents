import type { ReactNode } from "react";
import { PageHeading } from "./PageHeading";
import { PaneHeader } from "./PaneHeader";
import { usePageTitle, useShellView } from "./shellContext";

export interface PageProps {
  /** Tab title and heading. */
  title: string;
  subtitle?: ReactNode;
  /** Buttons at the end of the header row. */
  actions?: ReactNode;
  /**
   * Makes a sentence the h1 instead of the title (dashboard: "2 agents need you"). The top app bar then
   * stays empty. The tab title is still `title`.
   */
  sentence?: ReactNode;
  children?: ReactNode;
}

/** A single-column screen: header row, then content on the window margin with a measure under 72 characters. */
export function Page({ title, subtitle, actions, sentence, children }: PageProps) {
  return (
    <>
      {sentence !== undefined ? <SentenceTitle title={title} sentence={sentence} /> : <PaneHeader title={title} subtitle={subtitle} actions={actions} />}
      <div className="page">
        <div className="page__body">{children}</div>
      </div>
    </>
  );
}

function SentenceTitle({ title, sentence }: { title: string; sentence: ReactNode }) {
  usePageTitle(title);
  const { inlineMenu } = useShellView();
  return (
    <div className="page page--sentence">
      {inlineMenu}
      <PageHeading>{sentence}</PageHeading>
    </div>
  );
}
