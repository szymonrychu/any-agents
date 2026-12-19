import { useNavigate } from "@tanstack/react-router";
import type { AttentionItem, Session } from "@/api";
import { useAgents } from "@/api";
import { StateShape } from "@/ui";
import { LANES, liveChips } from "./model";

export function LiveAgentsBlock({ working, attention }: { working: readonly Session[]; attention: readonly AttentionItem[] }) {
  const navigate = useNavigate();
  const agents = useAgents();
  const chips = liveChips(agents.data ?? [], working, attention);
  if (chips.length === 0) return null;
  return (
    <section aria-labelledby="dash-live" className="dash-section">
      <h2 id="dash-live" className="type-title-large">
        Agents now
      </h2>
      <div className="live-lanes">
        {LANES.map(({ lane, title }) => {
          const inLane = chips.filter((c) => c.lane === lane);
          if (inLane.length === 0) return null;
          return (
            <div key={lane} className="live-lane">
              <h3 className="type-title-small">{title}</h3>
              <ul className="dash-plain">
                {inLane.map((c) => (
                  <li key={c.key}>
                    <a
                      className="live-chip type-label-large"
                      href={c.href}
                      onClick={(e) => {
                        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                        e.preventDefault();
                        void navigate({ to: "/agents", search: { agent: c.key } });
                      }}
                    >
                      <StateShape state={c.state} size={20} label={c.stateLabel} />
                      {c.name}
                      {c.stateLabel ? <span className="live-chip__reason type-label-small">{c.stateLabel}</span> : null}
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          );
        })}
      </div>
    </section>
  );
}
