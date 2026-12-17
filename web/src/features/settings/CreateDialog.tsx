import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { Button, Dialog, RadioGroup, Select, TextField } from "@/ui";
import type { ConfigKind } from "@/api";
import { nsSegment, kindPath, lowerTitle, singular } from "./kinds";

const NAME = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/;

/** Name and starting point of a new object. The editor opens on it; nothing is stored until it is reviewed. */
export function CreateDialog({ open, kind, namespaces, namespaced, names, onClose }: { open: boolean; kind: ConfigKind; namespaces: string[]; namespaced: boolean; names: string[]; onClose: () => void }) {
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [start, setStart] = useState<"empty" | "copy">("empty");
  const [source, setSource] = useState("");
  const [touched, setTouched] = useState(false);
  const [typed, setTyped] = useState("");
  const [picked, setPicked] = useState("");
  const namespace = !namespaced ? "" : namespaces.length === 0 ? typed.trim() : picked || namespaces[0]!;
  const error = !name ? "Give it a name" : !NAME.test(name) ? "Use lower case letters, digits and hyphens" : names.includes(name) ? "That name is taken" : undefined;
  const from = start === "copy" ? source || names[0] : undefined;
  const go = () => {
    setTouched(true);
    if (error || (namespaced && !namespace)) return;
    const q = new URLSearchParams({ name });
    if (from) q.set("from", from);
    onClose();
    void navigate({ href: `${kindPath(kind.id)}/${nsSegment(namespace)}/_new?${q.toString()}` });
  };
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={`New ${lowerTitle(singular(kind))}`}
      actions={
        <>
          <Button variant="text" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="text" onClick={go}>
            Continue
          </Button>
        </>
      }
    >
      <div className="create">
        <TextField label="Name" value={name} autoCapitalize="off" autoCorrect="off" spellCheck={false} error={touched ? error : undefined} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === "Enter" && go()} />
        {namespaced && namespaces.length > 1 && <Select label="Namespace" value={namespace} options={namespaces.map((n) => ({ value: n, label: n }))} onChange={setPicked} />}
        {namespaced && namespaces.length === 0 && <TextField label="Namespace" error={touched && !namespace ? "Say which namespace" : undefined} value={typed} autoCapitalize="off" spellCheck={false} onChange={(e) => setTyped(e.target.value)} />}
        <RadioGroup
          label="Start from"
          value={start}
          onChange={(v) => setStart(v as "empty" | "copy")}
          options={[
            { value: "empty", label: "The required fields only" },
            { value: "copy", label: "A copy of an existing one", disabled: names.length === 0 },
          ]}
        />
        {start === "copy" && names.length > 0 && <Select label="Copy of" value={from ?? names[0]!} options={names.map((n) => ({ value: n, label: n }))} onChange={setSource} />}
      </div>
    </Dialog>
  );
}
