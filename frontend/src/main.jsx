import { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import {
  RiHistoryLine,
  RiHome5Line,
  RiMoonLine,
  RiPulseLine,
  RiSlideshowLine,
  RiSunLine,
} from '@remixicon/react';
import { Button } from '@/components/base/buttons/button';
import { SearchField } from '@/components/base/search-field/search-field';
import { PillTab, PillTabList } from '@/components/base/tabs/pill-tab';
import { DirectionProvider } from '@/components/foundations/direction/direction';
import {
  applyTheme,
  applyThemeWithTransition,
  THEME_CHANGE_EVENT,
  THEME_STORAGE_KEY,
  useThemeMode,
} from '@/components/application/theme/theme-toggle';
import boardStyles from '@/styles/globals.css?inline';
import { installNativeBoardUI } from '@/native';

const navigationItems = [
  { href: '/', label: '首页', icon: RiHome5Line, match: path => path === '/' },
  { href: '/diagnostics', label: '排障工作台', icon: RiPulseLine, match: path => path === '/offline' || path.startsWith('/diagnostics') },
  { href: '/simulators', label: '模拟器', icon: RiSlideshowLine, match: path => path.startsWith('/simulators') },
  { href: '/history', label: '任务记录', icon: RiHistoryLine, match: path => path === '/history' },
];

function WorkbenchNavigation() {
  const [path, setPath] = useState(window.location.pathname);
  const [mobile, setMobile] = useState(() => window.matchMedia('(max-width: 48rem)').matches);
  useEffect(() => {
    const query = window.matchMedia('(max-width: 48rem)');
    const update = () => setMobile(query.matches);
    query.addEventListener('change', update);
    return () => query.removeEventListener('change', update);
  }, []);
  useEffect(() => {
    const update = () => setPath(window.location.pathname);
    window.addEventListener('popstate', update);
    window.addEventListener('pageshow', update);
    return () => {
      window.removeEventListener('popstate', update);
      window.removeEventListener('pageshow', update);
    };
  }, []);

  return (
    <PillTabList
      aria-label="主导航"
      className="workbench-board-tabs flex w-full flex-col gap-1 max-[48rem]:grid max-[48rem]:grid-cols-4"
      style={mobile ? { display: 'grid', gridColumn: '1 / -1', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', width: '100%' } : undefined}
    >
      {navigationItems.map(item => (
        <PillTab
          key={item.href}
          href={item.href}
          icon={item.icon}
          isSelected={item.match(path)}
          onSelect={() => setPath(item.href)}
          className="workbench-tab"
        >
          {item.label}
        </PillTab>
      ))}
    </PillTabList>
  );
}

function ThemeControl() {
  const theme = useThemeMode();
  const dark = theme === 'dark';
  const next = dark ? 'light' : 'dark';
  return (
    <Button
      id="theme-toggle-board"
      variant="ghost"
      size="small"
      leadingIcon={dark ? RiSunLine : RiMoonLine}
      className="workbench-setting"
      aria-pressed={dark}
      aria-label={dark ? '切换到浅色工作台' : '切换到暗夜示波器'}
      title="切换浅色 / 暗夜示波器主题"
      onClick={event => {
        const origin = event.clientX === 0 && event.clientY === 0 ? null : { x: event.clientX, y: event.clientY };
        void applyThemeWithTransition(next, {
          origin,
          element: event.currentTarget,
          duration: 450,
        });
      }}
    >
      {dark ? '浅色工作台' : '暗夜示波器'}
    </Button>
  );
}

function HistorySearch({ input }) {
  const [query, setQuery] = useState(input.value);
  useEffect(() => {
    const reset = () => setQuery('');
    window.addEventListener('workbench-history-search-reset', reset);
    return () => window.removeEventListener('workbench-history-search-reset', reset);
  }, []);

  return (
    <SearchField
      label="搜索记录"
      shape="rounded"
      value={query}
      placeholder="地址、文件名、协议或任务 ID"
      clearLabel="清除搜索"
      onChange={value => {
        setQuery(value);
        input.value = value;
        input.dispatchEvent(new Event('input', { bubbles: true }));
      }}
    />
  );
}

const style = document.createElement('style');
style.dataset.boardui = 'workbench';
style.textContent = boardStyles;
document.head.insertBefore(style, document.head.firstChild);

let currentTheme = document.documentElement.dataset.theme;
if (currentTheme !== 'dark' && currentTheme !== 'light') {
  try {
    currentTheme = localStorage.getItem('streamanalyzer.theme');
  } catch {}
}
if (currentTheme !== 'dark' && currentTheme !== 'light') {
  currentTheme = window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}
try {
  localStorage.setItem(THEME_STORAGE_KEY, currentTheme);
} catch {}
applyTheme(currentTheme, { persist: false });

window.addEventListener(THEME_CHANGE_EVENT, event => {
  const theme = event.detail;
  if (theme !== 'dark' && theme !== 'light') return;
  if (document.documentElement.dataset.theme === theme) return;
  window.dispatchEvent(new CustomEvent('workbench-board-theme', { detail: theme }));
});
window.addEventListener('workbench-theme-change', event => {
  const theme = event.detail?.theme;
  if (theme !== 'dark' && theme !== 'light') return;
  if (document.documentElement.classList.contains('dark') === (theme === 'dark')) return;
  applyTheme(theme, { persist: false });
});

const navigation = document.querySelector('.workbench-sections');
if (navigation) {
  createRoot(navigation).render(
    <DirectionProvider locale="zh-CN">
      <WorkbenchNavigation />
    </DirectionProvider>,
  );
}
const themeMount = document.getElementById('boardui-theme-toggle');
if (themeMount) {
  createRoot(themeMount).render(
    <DirectionProvider locale="zh-CN">
      <ThemeControl />
    </DirectionProvider>,
  );
}
const historySearch = document.getElementById('boardui-history-search');
const historyInput = document.getElementById('history-query');
if (historySearch && historyInput) {
  createRoot(historySearch).render(
    <DirectionProvider locale="zh-CN">
      <HistorySearch input={historyInput} />
    </DirectionProvider>,
  );
}
if (document.querySelector('.metrics, .stats-cards, #runningProgressFill')) {
  const pending = [];
  let ready = false;
  window.addEventListener('workbench-metrics-change', event => {
    if (!ready) pending.push({ type: 'workbench-metrics-change', detail: event.detail });
  });
  window.addEventListener('workbench-progress-change', event => {
    if (!ready) pending.push({ type: 'workbench-progress-change', detail: event.detail });
  });
  void import('@/metrics').then(({ installMetricBridge }) => {
    installMetricBridge();
    ready = true;
    for (const event of pending) {
      window.dispatchEvent(new CustomEvent(event.type, { detail: event.detail }));
    }
  });
}
if (document.getElementById('offlineChartSection') || document.getElementById('throughput-chart')) {
  const pending = [];
  let ready = false;
  window.addEventListener('workbench-chart-change', event => {
    if (!ready) pending.push(event.detail);
  });
  void import('@/charts').then(({ installChartBridge }) => {
    installChartBridge();
    ready = true;
    for (const detail of pending) {
      window.dispatchEvent(new CustomEvent('workbench-chart-change', { detail }));
    }
  });
}
installNativeBoardUI();
