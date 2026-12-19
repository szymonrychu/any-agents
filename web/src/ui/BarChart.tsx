import type { CommonProps } from "./common";

export interface BarSeries {
  name: string;
  tone: "primary" | "success" | "error";
}

export interface BarBucket {
  label: string;
  values: number[];
}

export interface BarChartProps extends CommonProps {
  label: string;
  series: BarSeries[];
  buckets: BarBucket[];
}

const BAR = 3;
const GAP = 2;
const HEIGHT = 100;

export function BarChart({ label, series, buckets, className, ...rest }: BarChartProps) {
  const max = Math.max(1, ...buckets.flatMap((b) => b.values));
  const group = series.length * BAR + GAP;
  return (
    <figure className={["bar-chart", className].filter(Boolean).join(" ")} {...rest}>
      <svg viewBox={`0 0 ${buckets.length * group} ${HEIGHT}`} preserveAspectRatio="none" role="img" aria-label={label} className="bar-chart__plot" focusable="false">
        {buckets.map((b, i) => (
          <g key={i}>
            <title>{`${b.label}: ${b.values.map((v, k) => `${v} ${series[k]!.name}`).join(", ")}`}</title>
            {b.values.map((v, k) => {
              const h = (v / max) * HEIGHT;
              return <rect key={k} className={`bar-chart__bar bar-chart__bar--${series[k]!.tone}`} x={i * group + k * BAR} y={HEIGHT - h} width={BAR} height={h} />;
            })}
          </g>
        ))}
      </svg>
      <figcaption className="bar-chart__legend type-body-medium">
        {series.map((s) => (
          <span key={s.name} className="bar-chart__key">
            <span className={`bar-chart__swatch bar-chart__bar--${s.tone}`} aria-hidden="true" />
            {s.name}
          </span>
        ))}
      </figcaption>
    </figure>
  );
}
