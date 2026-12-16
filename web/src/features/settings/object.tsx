import { useParams } from "@tanstack/react-router";
import ObjectEditor from "./ObjectEditor";

export default function SettingsObject() {
  const { kind, name } = useParams({ strict: false });
  if (!kind || !name) return null;
  return <ObjectEditor key={`${kind}/${name}`} slug={kind} name={name} />;
}
