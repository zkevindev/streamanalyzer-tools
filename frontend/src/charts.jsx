import { useId } from 'react';
import { createRoot } from 'react-dom/client';
import {
  Area,
  Bar,
  CartesianGrid,
  Cell,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { DirectionProvider } from '@/components/foundations/direction/direction';
import { cx } from '@/utils/cx';

const colors = {
  accent: 'var(--color-chart-6-active)',
  secondary: 'var(--color-chart-4-active)',
  neutral: 'var(--color-chart-neutral)',
  success: 'var(--color-chart-7-active)',
  danger: 'var(--color-chart-3-active)',
  warning: 'var(--color-chart-8-active)',
};

function formatValue(value, unit) {
  const number = Number(value);
  if (!Number.isFinite(number)) return '—';
  const formatted = Math.abs(number) >= 1000
    ? number.toLocaleString('zh-CN', { maximumFractionDigits: 1 })
    : number.toLocaleString('zh-CN', { maximumFractionDigits: 2 });
  return unit ? `${formatted} ${unit}` : formatted;
}

function ChartTooltip({ active, payload, label, unit }) {
  if (!active || !payload?.length) return null;
  return (
    <div className="flex flex-col gap-1 rounded-2lg border border-separator-border bg-background-full p-3 shadow-dropdown">
      <p className="text-caption-1-semibold text-text-secondary">{label}</p>
      {payload.map(item => (
        <div key={item.dataKey} className="flex items-center justify-between gap-4 text-caption-1-medium">
          <span className="flex items-center gap-1.5 text-text-secondary">
            <span className="size-2 rounded-full" style={{ background: item.color || item.fill }} aria-hidden />
            {item.name}
          </span>
          <span className="text-text-primary tabular-nums">{formatValue(item.value, unit)}</span>
        </div>
      ))}
    </div>
  );
}

function TimeSeriesChart({ title, subtitle, unit, data, series }) {
  const gradientId = useId();
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  return (
    <section className="flex h-[280px] min-w-0 flex-col gap-4 rounded-2xl bg-background-secondary-default p-4" aria-label={title}>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-0.5">
          <h3 className="text-body-medium text-text-primary">{title}</h3>
          {subtitle && <p className="text-caption-1-medium text-text-secondary">{subtitle}</p>}
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {series.map(item => (
            <span key={item.key} className="flex items-center gap-1.5 text-caption-1-medium text-text-secondary">
              <span className="size-2 rounded-full" style={{ background: colors[item.color || 'accent'] }} aria-hidden />
              {item.label}
            </span>
          ))}
        </div>
      </div>
      <div className="min-h-0 flex-1">
        <ResponsiveContainer width="100%" height="100%">
          <ComposedChart data={data} accessibilityLayer margin={{ top: 4, right: 8, bottom: 0, left: -12 }}>
            <defs>
              <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="var(--color-chart-6)" stopOpacity={0.35} />
                <stop offset="100%" stopColor="var(--color-chart-6)" stopOpacity={0} />
              </linearGradient>
            </defs>
            <CartesianGrid vertical={false} stroke="var(--color-chart-track)" strokeDasharray="3 4" />
            <XAxis dataKey="label" tickLine={false} axisLine={false} tickMargin={10} interval="preserveStartEnd" tick={{ fontSize: 11, fill: 'var(--color-text-tertiary)' }} />
            <YAxis tickLine={false} axisLine={false} tickCount={4} tick={{ fontSize: 11, fill: 'var(--color-text-tertiary)' }} />
            <Tooltip content={<ChartTooltip unit={unit} />} cursor={{ stroke: 'var(--color-chart-cursor)', strokeDasharray: '4 4' }} />
            {series.map(item => {
              const color = colors[item.color || 'accent'];
              if (item.type === 'bar') {
                return (
                  <Bar key={item.key} dataKey={item.key} name={item.label} fill={color} radius={[3, 3, 0, 0]} isAnimationActive={!reduced} animationDuration={350}>
                    {data.map((point, index) => <Cell key={point.label || index} fill={point.key ? colors.danger : color} />)}
                  </Bar>
                );
              }
              if (item.type === 'area') {
                return <Area key={item.key} type="monotone" dataKey={item.key} name={item.label} stroke={color} strokeWidth={2} fill={`url(#${gradientId})`} dot={false} isAnimationActive={!reduced} animationDuration={350} />;
              }
              return <Line key={item.key} type="monotone" dataKey={item.key} name={item.label} stroke={color} strokeWidth={2} strokeDasharray={item.dashed ? '5 4' : undefined} dot={false} activeDot={{ r: 4 }} isAnimationActive={!reduced} animationDuration={350} />;
            })}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </section>
  );
}

export function installChartBridge() {
  const mounted = new Map();
  window.addEventListener('workbench-chart-change', event => {
    const { id, values, ...config } = event.detail || {};
    const source = document.getElementById(id);
    if (!source || !Array.isArray(values)) return;
    let entry = mounted.get(id);
    if (!entry) {
      const mount = document.createElement('div');
      mount.id = `boardui-${id}`;
      mount.className = cx(source.className, 'boardui-chart');
      mount.dataset.boarduiNative = 'true';
      source.after(mount);
      entry = { mount, root: createRoot(mount) };
      mounted.set(id, entry);
    }
    source.hidden = true;
    source.setAttribute('aria-hidden', 'true');
    const legacyTitle = source.parentElement?.querySelector(':scope > .chart-title');
    if (legacyTitle) legacyTitle.hidden = true;
    entry.mount.hidden = values.length === 0;
    entry.root.render(
      <DirectionProvider locale="zh-CN">
        <TimeSeriesChart {...config} data={values} />
      </DirectionProvider>,
    );
  });
}
