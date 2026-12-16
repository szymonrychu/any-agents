import { useId } from "react";
import { Page } from "@/app/Page";
import { useRailMode } from "@/app/navPrefs";
import type { RailMode } from "@/app/navPrefs";
import { NAMED_SEEDS, setPrefs, useThemePrefs } from "@/theme";
import type { ContrastPref, SchemePref } from "@/theme";
import { Button, ButtonGroup, Icon } from "@/ui";
import "./appearance.css";

const SCHEMES: { value: SchemePref; label: string }[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

const CONTRASTS: { value: ContrastPref; label: string }[] = [
  { value: "system", label: "System" },
  { value: "standard", label: "Standard" },
  { value: "high", label: "High" },
];

const RAIL: { value: RailMode; label: string }[] = [
  { value: "expanded", label: "Expanded" },
  { value: "collapsed", label: "Collapsed" },
  { value: "hidden", label: "Hidden" },
];

function Choice<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string;
  options: readonly { value: T; label: string }[];
  value: T;
  onChange: (v: T) => void;
}) {
  return (
    <ButtonGroup label={label} variant="connected" size="small">
      {options.map((o) => (
        <Button
          key={o.value}
          variant={o.value === value ? "filled" : "outlined"}
          toggle
          selected={o.value === value}
          aria-current={o.value === value ? "true" : undefined}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </Button>
      ))}
    </ButtonGroup>
  );
}

function Section({ title, hint, children }: { title: string; hint?: string; children: React.ReactNode }) {
  const id = useId();
  return (
    <section className="appearance__section" aria-labelledby={id}>
      <h2 id={id} className="type-title-medium">
        {title}
      </h2>
      {hint && <p className="type-body-medium appearance__hint">{hint}</p>}
      {children}
    </section>
  );
}

export default function Appearance() {
  const prefs = useThemePrefs();
  const [rail, setRail] = useRailMode();
  const named = NAMED_SEEDS.some((s) => s.value.toLowerCase() === prefs.seed.toLowerCase());
  const name = useId();

  return (
    <Page title="Appearance">
      <Section title="Theme" hint="System follows your device.">
        <Choice label="Theme" options={SCHEMES} value={prefs.scheme} onChange={(scheme) => setPrefs({ scheme })} />
      </Section>

      <Section title="Color" hint="The whole app takes its colors from this one.">
        <fieldset className="swatches">
          <legend className="visually-hidden">Color</legend>
          {NAMED_SEEDS.map((s) => (
            <label key={s.name} className="swatch">
              <input
                type="radio"
                name={name}
                value={s.value}
                checked={prefs.seed.toLowerCase() === s.value.toLowerCase()}
                onChange={() => setPrefs({ seed: s.value })}
              />
              <span className="swatch__dot" style={{ "--swatch": s.value } as React.CSSProperties} />
              <span className="swatch__name type-label-large">{s.name}</span>
            </label>
          ))}
          <label className="swatch">
            <input type="radio" name={name} value="custom" checked={!named} onChange={() => setPrefs({ seed: prefs.seed })} />
            <span className="swatch__dot swatch__dot--custom" data-active={!named ? "" : undefined} style={{ "--swatch": prefs.seed } as React.CSSProperties}>
              <Icon name="palette" />
              <input
                className="swatch__picker"
                type="color"
                aria-label="Custom color"
                value={prefs.seed.toLowerCase()}
                onChange={(e) => setPrefs({ seed: e.target.value })}
              />
            </span>
            <span className="swatch__name type-label-large">Custom</span>
          </label>
        </fieldset>
      </Section>

      <Section title="Contrast" hint="High contrast makes text and borders stronger. System follows your device.">
        <Choice label="Contrast" options={CONTRASTS} value={prefs.contrast} onChange={(contrast) => setPrefs({ contrast })} />
      </Section>

      <Section title="Navigation" hint="On wide windows the navigation can be expanded, collapsed to icons, or hidden. Hidden leaves a menu button at the top.">
        <Choice label="Navigation on wide windows" options={RAIL} value={rail} onChange={setRail} />
      </Section>

      <Section title="Keyboard">
        <p className="type-body-medium">
          Press <kbd>[</kbd> to cycle the navigation through expanded, collapsed and hidden. On a phone it opens the menu. It does not
          work while you type in a field.
        </p>
      </Section>
    </Page>
  );
}
