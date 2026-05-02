import type { ReactNode } from "react";

interface MetricTileProps {
  title: string;
  value: ReactNode;
  hint?: ReactNode;
}

export function MetricTile({ title, value, hint }: MetricTileProps) {
  return (
    <div className="rounded-xl border border-white/[0.07] bg-white/[0.03] p-5 border-l-4 border-l-amber-400/30">
      <div className="text-[11px] uppercase tracking-widest text-stone-500">{title}</div>
      <div className="mt-3 font-mono text-3xl text-stone-100">{value}</div>
      {hint ? <div className="mt-2 text-sm text-stone-400">{hint}</div> : null}
    </div>
  );
}
