import { useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useConfigObjects } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { Button, Select, TextField } from "@/ui";
import { SECRETS, knownNamespaces, objectPath } from "./kinds";

/** /settings/<kind>. The objects of a kind are the lane beside; only Secrets, which are never listed, has a page of its own. */
export default function SettingsKind() {
  const { kind } = useParams({ strict: false });
  return kind === SECRETS ? <SecretsLookup /> : null;
}

/** Secrets are never listed: one opens by the name an object refers to. */
function SecretsLookup() {
  const navigate = useNavigate();
  const namespaces = knownNamespaces(useConfigObjects("agents").data);
  const [picked, setNamespace] = useState("");
  const namespace = picked || namespaces[0] || "";
  const [name, setName] = useState("");
  return (
    <>
      <PaneHeader title="Secrets" />
      <div className="objgroup objgroup__new">
        <p className="type-body-medium">Secrets are never listed. Open one by the name an object refers to. Only its key names show, never a value.</p>
        {namespaces.length > 1 && <Select label="Namespace" value={namespace} options={namespaces.map((n) => ({ value: n, label: n }))} onChange={setNamespace} />}
        {namespaces.length === 0 && <TextField label="Namespace" value={picked} autoCapitalize="off" spellCheck={false} onChange={(e) => setNamespace(e.target.value)} />}
        <TextField label="Name" value={name} autoCapitalize="off" spellCheck={false} onChange={(e) => setName(e.target.value)} />
        <Button variant="tonal" disabled={!name || !namespace} onClick={() => void navigate({ to: objectPath(SECRETS, namespace, name) })}>
          Open
        </Button>
      </div>
    </>
  );
}
