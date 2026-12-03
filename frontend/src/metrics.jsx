import {
  RiBarChart2Line,
  RiDatabase2Line,
  RiErrorWarningLine,
  RiGlobalLine,
  RiTimeLine,
  RiVideoLine,
  RiVolumeUpLine,
} from '@remixicon/react';
import { createRoot } from 'react-dom/client';
import { StatCards } from '@/components/application/dashboard/stat-cards';
import { ProgressBar } from '@/components/base/progress/progress';
import { DirectionProvider } from '@/components/foundations/direction/direction';

function metricIcon(label, warning) {
  if (warning) return RiErrorWarningLine;
  if (/音频|audio|声音|静音/i.test(label)) return RiVolumeUpLine;
  if (/视频|帧|分辨率|编码|GOP|B 帧/i.test(label)) return RiVideoLine;
  if (/字节|流量|大小|包数|存储|payload|bytes/i.test(label)) return RiDatabase2Line;
  if (/网络|HTTP|RTSP|RTP|RTCP|SSRC|Jitter|连接|地址/i.test(label)) return RiGlobalLine;
  if (/时间|耗时|延迟|间隔|时长|DTS|PTS|PCR|偏移|时钟|Jitter/i.test(label)) return RiTimeLine;
  return RiBarChart2Line;
}

export function installMetricBridge() {
  const mounted = new Map();
  const progress = new Map();
  window.addEventListener('workbench-progress-change', event => {
    const { id, value, label } = event.detail || {};
    const source = document.getElementById(id);
    const track = source?.parentElement;
    if (!source || !track) return;
    let entry = progress.get(id);
    if (!entry) {
      const mount = document.createElement('div');
      mount.id = `boardui-${id}`;
      mount.dataset.boarduiNative = 'true';
      track.after(mount);
      entry = { mount, root: createRoot(mount) };
      progress.set(id, entry);
    }
    track.hidden = true;
    entry.root.render(
      <DirectionProvider locale="zh-CN">
        <ProgressBar aria-label={label} value={Number(value) || 0} showValueLabel={false} />
      </DirectionProvider>,
    );
  });
  window.addEventListener('workbench-metrics-change', event => {
    const { id, values } = event.detail || {};
    const source = document.getElementById(id);
    if (!source || !Array.isArray(values)) return;
    let entry = mounted.get(id);
    if (!entry) {
      const mount = document.createElement('div');
      mount.id = `boardui-${id}`;
      mount.className = id === 'metrics' ? 'metrics-board' : 'stats-board';
      mount.dataset.boarduiNative = 'true';
      source.after(mount);
      entry = { mount, root: createRoot(mount) };
      mounted.set(id, entry);
    }
    source.hidden = true;
    source.setAttribute('aria-hidden', 'true');
    entry.mount.hidden = values.length === 0;
    const stats = values.map(item => {
      const label = String(item.label ?? item.k ?? '');
      const warning = Boolean(item.warn || item.cls === 'warn' || item.cls === 'error');
      return {
        icon: metricIcon(label, warning),
        label,
        value: String(item.value ?? item.v ?? '—'),
        detail: item.detail ?? item.sub,
      };
    });
    entry.root.render(
      <DirectionProvider locale="zh-CN">
        <StatCards stats={stats} columns={4} className="boardui-stat-grid" />
      </DirectionProvider>,
    );
  });
}
