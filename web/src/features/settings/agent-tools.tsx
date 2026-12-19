import { useAgentTools, useCan, usePutAgentTools } from "@/api";
import { Page } from "@/app/Page";
import { QueryGate } from "@/app/LoadProblem";
import { Switch, useSnackbar } from "@/ui";
import "./settings.css";

export default function AgentTools() {
  const q = useAgentTools();
  const can = useCan("agent_tools_put");
  const put = usePutAgentTools();
  const snackbar = useSnackbar();
  return (
    <Page title="Agent tools" subtitle="Which operations kagent agents may call in this service">
      <QueryGate query={q} what="The agent tools did not load" works="The rest of Settings still works.">
        {(tools) => (
          <div className="agent-tools">
            {!can && <p className="type-body-medium" role="note">You can look at these settings but not change them.</p>}
            {tools.map((t) => (
              <Switch
                key={t.name}
                label={`${t.name} (${t.kind}): ${t.summary}`}
                checked={t.enabled}
                disabled={!can || put.isPending}
                onChange={(on) =>
                  put.mutate(tools.filter((x) => (x.name === t.name ? on : x.enabled)).map((x) => x.name), {
                    onError: (e) => snackbar.show({ message: e.message }),
                  })
                }
              />
            ))}
          </div>
        )}
      </QueryGate>
    </Page>
  );
}
