import { buttonStyles } from '@/components/base/buttons/button';
import { inputElementClassName, inputFieldClassName } from '@/components/base/input/input';
import { CHIP_COLORS } from '@/components/base/badges/chip';
import { cx } from '@/utils/cx';
import nativeStyles from '@/native.css?inline';

const chipBase = 'inline-flex items-center justify-center rounded-md px-1.5 py-1 text-caption-1-medium whitespace-nowrap';
const buttonSelector = 'button:not(.workbench-tab):not(.button-press-motion):not([data-boardui-native]), .button:not([data-boardui-native]), .btn:not([data-boardui-native])';
const inputSelector = 'input:not([type="checkbox"]):not([type="radio"]):not([type="file"]):not([type="hidden"]):not(.bg-transparent):not([data-boardui-native]), select:not([data-boardui-native]), textarea:not([data-boardui-native])';
const panelSelector = '.panel:not([data-boardui-native]), .card:not([data-boardui-native]), .compare-panel:not([data-boardui-native]), .history-list:not([data-boardui-native]), .home-hero:not([data-boardui-native]), .home-tool-list:not([data-boardui-native]), .home-simulator-groups:not([data-boardui-native]), .drawer-panel:not([data-boardui-native]), dialog:not([data-boardui-native])';
const statSelector = '.metrics > div:not([data-boardui-native]), .stat-card:not([data-boardui-native]), .sim-metrics > div:not([data-boardui-native])';
const chipSelector = '.status:not([data-boardui-native]), .severity:not([data-boardui-native]), .pill:not([data-boardui-native]), .pusher-status:not([data-boardui-native]), .pusher-badge:not([data-boardui-native]), .proto-badge:not([data-boardui-native])';
const codeSelector = '.meta-box:not([data-boardui-native]), .event-packet:not([data-boardui-native]), .hex-wrap:not([data-boardui-native]), .hex-view:not([data-boardui-native]), .sei-text:not([data-boardui-native]), .pusher-task-logs pre:not([data-boardui-native])';

function addClasses(element, classes) {
  element.classList.add(...cx(classes).split(' ').filter(Boolean));
  element.dataset.boarduiNative = 'true';
}

function buttonVariant(element) {
  if (element.classList.contains('danger')) return 'danger';
  if (element.matches('.secondary, .history-button')) return 'secondary';
  if (element.matches('.history-reset, .box-toggle, .profile-entry, .trace-row, .workbench-setting')) return 'ghost';
  return 'primary';
}

function chipColor(element) {
  const state = `${element.dataset.status || ''} ${element.dataset.severity || ''} ${element.className}`.toLowerCase();
  if (/(failed|error|danger|interrupt|anomaly)/.test(state)) return 'rose';
  if (/(warn|partial|starting|pending|queued)/.test(state)) return 'yellow';
  if (/(done|passed|pushing|success|\bok\b)/.test(state)) return 'lime';
  if (/(running|active|info|replay)/.test(state)) return 'blue';
  return 'neutral';
}

function enhance(root) {
  const each = (selector, callback) => {
    if (root instanceof Element && root.matches(selector)) callback(root);
    root.querySelectorAll?.(selector).forEach(callback);
  };
  each(buttonSelector, element => {
    const variant = buttonVariant(element);
    addClasses(element, [
      buttonStyles.base,
      buttonStyles.size[element.classList.contains('sm') ? 'small' : 'medium'],
      buttonStyles.variant[variant],
      variant === 'secondary' && 'boardui-native-button-secondary',
      variant === 'ghost' && 'boardui-native-button-ghost',
    ]);
  });
  each(inputSelector, element => {
    addClasses(element, [
      inputFieldClassName({ isFocusWithin: false, isHovered: false, isDisabled: element.disabled, isInvalid: false }),
      inputElementClassName,
      'boardui-native-input',
    ]);
  });
  each('input[type="checkbox"]:not([data-boardui-native]), input[type="radio"]:not([data-boardui-native])', element => {
    addClasses(element, 'accent-accent-500');
  });
  each(panelSelector, element => addClasses(element, 'boardui-native-panel'));
  each('details:not([data-boardui-native])', element => addClasses(element, 'boardui-native-disclosure'));
  each('table:not([data-boardui-native])', element => addClasses(element, 'bui-table bui-table-sm boardui-native-table'));
  each(statSelector, element => addClasses(element, 'boardui-native-stat'));
  each(chipSelector, element => addClasses(element, [chipBase, CHIP_COLORS[chipColor(element)]]));
  each(codeSelector, element => addClasses(element, 'boardui-native-code'));
}

export function installNativeBoardUI() {
  const style = document.createElement('style');
  style.dataset.boardui = 'native-workbench';
  style.textContent = nativeStyles;
  document.head.appendChild(style);
  enhance(document);
  const observer = new MutationObserver(records => {
    for (const record of records) {
      for (const node of record.addedNodes) {
        if (node instanceof Element) enhance(node);
      }
    }
  });
  observer.observe(document.body, { childList: true, subtree: true });
  return observer;
}
