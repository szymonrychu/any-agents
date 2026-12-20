export interface SpecTab {
  value: string;
  label: string;
}

export function SpecTabs({ label, tabs, value, onSelect }: { label: string; tabs: SpecTab[]; value: string; onSelect: (value: string) => void }) {
  return (
    <div role="tablist" aria-label={label} className="spc-tabs">
      {tabs.map((t) => (
        <button
          key={t.value}
          type="button"
          role="tab"
          id={`tab-${t.value}`}
          aria-controls={`panel-${t.value}`}
          aria-selected={t.value === value}
          className="spc-tab type-label-large"
          onClick={() => onSelect(t.value)}
        >
          {t.label}
        </button>
      ))}
    </div>
  );
}
