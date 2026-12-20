import { useEffect, useRef, useState } from "react";
import { useThemePrefs } from "@/theme";
import { CodeBlock } from "./CodeBlock";

let seq = 0;

/** Parses mermaid's SVG so a strict CSP accepts it: <style> goes to an adopted stylesheet, style= attributes are renamed before parsing (WebKit reports parsed style attributes as violations) and applied through the CSSOM. */
function toNode(svg: string): { node: Node; sheets: CSSStyleSheet[] } {
  const renamed = svg.replace(/(<[^<>]*?\s)style=/g, "$1data-mstyle=");
  const root = new DOMParser().parseFromString(renamed, "image/svg+xml").documentElement;
  const sheets: CSSStyleSheet[] = [];
  root.querySelectorAll("style").forEach((s) => {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(s.textContent ?? "");
    sheets.push(sheet);
    s.remove();
  });
  const node = document.importNode(root, true) as Element;
  for (const el of [node, ...node.querySelectorAll("[data-mstyle]")]) {
    const css = el.getAttribute("data-mstyle");
    if (css === null) continue;
    el.removeAttribute("data-mstyle");
    const style = (el as Element & ElementCSSInlineStyle).style;
    for (const decl of css.split(";")) {
      const at = decl.indexOf(":");
      if (at < 1) continue;
      const important = decl.includes("!important");
      style.setProperty(decl.slice(0, at).trim(), decl.slice(at + 1).replace("!important", "").trim(), important ? "important" : "");
    }
  }
  return { node, sheets };
}

/** A mermaid diagram. The source stays a code block until the diagram is ready, while it streams and when it does not parse. */
export function MermaidDiagram({ text, streaming }: { text: string; streaming?: boolean }) {
  const prefs = useThemePrefs();
  const host = useRef<HTMLElement>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    if (streaming) return;
    let cancelled = false;
    let sheets: CSSStyleSheet[] = [];
    void (async () => {
      try {
        const { default: mermaid } = await import("mermaid");
        const dark = document.documentElement.dataset.theme === "dark";
        // htmlLabels is a valid option the typings lack; labels stay SVG text so no foreignObject style is needed.
        const untyped = { htmlLabels: false };
        mermaid.initialize({ startOnLoad: false, securityLevel: "strict", theme: dark ? "dark" : "default", ...untyped });
        const { svg } = await mermaid.render(`mermaid-${++seq}`, text);
        if (cancelled || !host.current) return;
        const out = toNode(svg);
        sheets = out.sheets;
        document.adoptedStyleSheets = [...document.adoptedStyleSheets, ...sheets];
        host.current.replaceChildren(out.node);
        setReady(true);
      } catch {
        if (!cancelled) setReady(false);
      }
    })();
    return () => {
      cancelled = true;
      document.adoptedStyleSheets = document.adoptedStyleSheets.filter((s) => !sheets.includes(s));
    };
  }, [text, streaming, prefs]);

  return (
    <>
      <figure ref={host} className="mermaid" hidden={!ready} />
      {!ready && <CodeBlock text={text} label="mermaid" />}
    </>
  );
}
