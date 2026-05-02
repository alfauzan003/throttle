interface LinePoint {
  label: string;
  value: number;
}

interface LineChartProps {
  points: LinePoint[];
  stroke?: string;
  emptyLabel?: string;
}

export function LineChart({ points, stroke = "#c9aa60", emptyLabel = "No data yet" }: LineChartProps) {
  if (points.length === 0) {
    return <div className="flex h-56 items-center justify-center rounded-2xl border border-dashed border-stone-800 text-sm text-stone-500">{emptyLabel}</div>;
  }

  const width = 600;
  const height = 220;
  const padding = 24;
  const max = Math.max(...points.map((point) => point.value), 1);
  const path = points
    .map((point, index) => {
      const x = padding + (index * (width - padding * 2)) / Math.max(points.length - 1, 1);
      const y = height - padding - (point.value / max) * (height - padding * 2);
      return `${index === 0 ? "M" : "L"} ${x} ${y}`;
    })
    .join(" ");

  return (
    <div className="rounded-2xl border border-stone-800/80 bg-black/20 p-4">
      <svg viewBox={`0 0 ${width} ${height}`} className="h-56 w-full">
        <line x1={padding} y1={height - padding} x2={width - padding} y2={height - padding} stroke="rgba(120,113,108,0.45)" />
        <path d={path} fill="none" stroke={stroke} strokeWidth="3" strokeLinejoin="round" strokeLinecap="round" />
      </svg>
      <div className="mt-3 flex flex-wrap gap-3 text-xs text-stone-500">
        {points.map((point) => (
          <span key={point.label}>
            {point.label}: {point.value.toFixed(2)}
          </span>
        ))}
      </div>
    </div>
  );
}
