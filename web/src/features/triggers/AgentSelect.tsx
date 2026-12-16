import { useAgents } from "@/api";
import { Select } from "@/ui";

export interface AgentSelectProps {
  value: string;
  onChange: (value: string) => void;
  error?: string;
  disabled?: boolean;
}

/** Picks the agent template a run starts. An agent that no longer exists stays visible, marked, so nothing is lost silently. */
export function AgentSelect({ value, onChange, error, disabled }: AgentSelectProps) {
  const agents = useAgents();
  const list = agents.data ?? [];
  const known = list.find((a) => a.name === value);
  const options = list.map((a) => ({ value: a.name, label: a.ready ? a.name : `${a.name} (updating)` }));
  if (value && !known) options.unshift({ value, label: agents.data ? `${value} (not found)` : value });
  const helper = known ? known.description : agents.isError ? "The list of agents did not load." : undefined;
  return <Select label="Agent" value={value} onChange={onChange} options={options} error={error} helper={helper} disabled={disabled || (!agents.data && !agents.isError)} />;
}
