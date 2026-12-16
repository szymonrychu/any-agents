import { IconButton, useSnackbar } from "@/ui";

export interface CodeBlockProps {
  text: string;
  /** Names the block for assistive technology and shows above it: "Input", "Output", "typescript". */
  label: string;
}

/** Code in its own scrolling box, with copy. The box scrolls, never the page. */
export function CodeBlock({ text, label }: CodeBlockProps) {
  const snackbar = useSnackbar();
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      snackbar.show({ message: `Copied ${label.toLowerCase()}` });
    } catch {
      snackbar.show({ message: "Copy did not work in this browser" });
    }
  };
  return (
    <div className="code-block">
      <div className="code-block__bar">
        <span className="type-label-medium">{label}</span>
        <IconButton icon="content_copy" label={`Copy ${label.toLowerCase()}`} onClick={() => void copy()} />
      </div>
      <pre className="code-block__pre type-body-small" tabIndex={0} aria-label={label}>
        <code>{text}</code>
      </pre>
    </div>
  );
}
