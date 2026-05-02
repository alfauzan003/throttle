interface DonutSlice {
  label: string;
  value: number;
  color: string;
}

interface DonutChartProps {
  slices: DonutSlice[];
  centerLabel: string;
}

export function DonutChart({ slices, centerLabel }: DonutChartProps) {
  const total = slices.reduce((sum, slice) => sum + slice.value, 0);
  const safeTotal = total || 1;
  let cursor = 0;
  const gradientStops = slices
    .map((slice) => {
      const start = (cursor / safeTotal) * 100;
      cursor += slice.value;
      const end = (cursor / safeTotal) * 100;
      return `${slice.color} ${start}% ${end}%`;
    })
    .join(", ");

  return (
    <div className="rounded-2xl border border-stone-800/80 bg-black/20 p-4">
      <div className="flex items-center justify-center">
        <div
          className="relative flex h-44 w-44 items-center justify-center rounded-full"
          style={{ background: `conic-gradient(${gradientStops || "#444"})` }}
        >
          <div className="flex h-24 w-24 flex-col items-center justify-center rounded-full bg-[#0b0d10] text-center">
            <div className="font-mono text-2xl text-stone-100">{total}</div>
            <div className="text-[11px] uppercase tracking-[0.2em] text-stone-500">{centerLabel}</div>
          </div>
        </div>
      </div>
      <div className="mt-4 space-y-2 text-sm text-stone-300">
        {slices.map((slice) => (
          <div key={slice.label} className="flex items-center justify-between gap-3">
            <div className="flex items-center gap-2">
              <span className="inline-block h-2.5 w-2.5 rounded-full" style={{ backgroundColor: slice.color }} />
              <span>{slice.label}</span>
            </div>
            <span className="font-mono text-stone-400">{slice.value}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
