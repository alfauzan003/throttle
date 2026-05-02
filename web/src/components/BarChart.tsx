interface BarDatum {
  label: string;
  value: number;
}

interface BarChartProps {
  rows: BarDatum[];
  emptyLabel?: string;
}

export function BarChart({ rows, emptyLabel = "No data yet" }: BarChartProps) {
  if (rows.length === 0) {
    return <div className="flex h-56 items-center justify-center rounded-2xl border border-dashed border-stone-800 text-sm text-stone-500">{emptyLabel}</div>;
  }

  const max = Math.max(...rows.map((row) => row.value), 1);

  return (
    <div className="rounded-2xl border border-stone-800/80 bg-black/20 p-4">
      <div className="flex h-56 items-end gap-3">
        {rows.map((row) => (
          <div key={row.label} className="flex min-w-0 flex-1 flex-col items-center gap-2">
            <div className="text-xs text-stone-400">{row.value}</div>
            <div className="w-full rounded-t-xl bg-gradient-to-t from-amber-500 to-amber-300" style={{ height: `${Math.max((row.value / max) * 160, 10)}px` }} />
            <div className="line-clamp-2 text-center text-xs text-stone-500">{row.label}</div>
          </div>
        ))}
      </div>
    </div>
  );
}
