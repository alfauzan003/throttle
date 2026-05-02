import type { ReactNode } from "react";

interface MetricTileProps {
  title: string;
  value: ReactNode;
  hint?: ReactNode;
}

export function MetricTile({ title, value, hint }: MetricTileProps) {
  return (
    <div className="rounded-2xl border border-stone-800/80 bg-black/20 p-5 shadow-[0_16px_40px_rgba(0,0,0,0.25)]">
      <div className="text-xs uppercase tracking-[0.25em] text-stone-500">{title}</div>
      <div className="mt-3 font-mono text-3xl text-stone-100">{value}</div>
      {hint ? <div className="mt-2 text-sm text-stone-400">{hint}</div> : null}
    </div>
  );
}
