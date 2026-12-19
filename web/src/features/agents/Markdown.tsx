import { isValidElement, memo, useMemo } from "react";
import type { ComponentProps, ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import type { Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { CodeBlock } from "./CodeBlock";
import { MermaidDiagram } from "./MermaidDiagram";

function textOf(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (isValidElement<{ children?: ReactNode }>(node)) return textOf(node.props.children);
  return "";
}

function languageOf(node: ReactNode): string {
  if (isValidElement<{ className?: string }>(node)) {
    const m = /language-([\w-]+)/.exec(node.props.className ?? "");
    if (m) return m[1]!;
  }
  return "Code";
}

const baseComponents: Components = {
  a: ({ href, children }) => (
    <a href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  ),
  // Pictures are not loaded: the policy only allows our own images. The link says what it was.
  img: ({ src, alt }) => (
    <a href={typeof src === "string" ? src : undefined} target="_blank" rel="noopener noreferrer">
      {alt || "image"}
    </a>
  ),
  table: ({ children }: ComponentProps<"table">) => (
    <div className="md__table" tabIndex={0} role="region" aria-label="Table">
      <table>{children}</table>
    </div>
  ),
};

/** Markdown from an agent. No raw HTML: tags in the text are shown as text. Links open in a new tab. */
export const Markdown = memo(function Markdown({ text, streaming }: { text: string; streaming?: boolean }) {
  const components = useMemo<Components>(
    () => ({
      ...baseComponents,
      pre: ({ children }) => {
        const first = Array.isArray(children) ? children[0] : children;
        const code = textOf(children).replace(/\n$/, "");
        const label = languageOf(first);
        return label === "mermaid" ? <MermaidDiagram text={code} streaming={streaming} /> : <CodeBlock text={code} label={label} />;
      },
    }),
    [streaming],
  );
  return (
    <div className="md type-body-medium">
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={components}>
        {text}
      </ReactMarkdown>
    </div>
  );
});
