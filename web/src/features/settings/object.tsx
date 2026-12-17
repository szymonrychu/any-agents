import { useParams } from "@tanstack/react-router";
import ObjectEditor from "./ObjectEditor";
import { nsFromSegment } from "./kinds";

export default function SettingsObject() {
  const { kind, namespace, name } = useParams({ strict: false });
  if (!kind || !namespace || !name) return null;
  const ns = nsFromSegment(namespace);
  return <ObjectEditor key={`${kind}/${ns}/${name}`} kindId={kind} namespace={ns} name={name} />;
}
