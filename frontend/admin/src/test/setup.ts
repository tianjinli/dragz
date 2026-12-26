import '@testing-library/jest-dom/vitest';
import { configure } from '@testing-library/react';
// Components translate through a shared i18next singleton; initialise it for
// every test file so t() returns real copy instead of raw keys.
import '@/i18n';
import { afterAll, afterEach, vi } from 'vitest';

// jsdom has no ResizeObserver. Provide a no-op stub so antd Input/Drawer can
// mount. Do not auto-fire callbacks: eager observe→setState storms remount
// form controls (e.g. IconPicker) and drop ephemeral open state under load.
class ResizeObserverStub {
  disconnect() {}
  observe() {}
  unobserve() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverStub);

// antd's Form debounce (useDebounce -> @rc-component/util useDelayState)
// schedules state updates on setTimeout(<=10ms) and never cancels the pending
// timer on unmount. React 19 commits those updates through its scheduler, which
// uses Node's setImmediate (not cancelled by jsdom's window.close()) and reads
// `window.event` in the passive-effect callback. When vitest tears the jsdom
// environment down, `globalThis.window` is deleted; a scheduler tick landing
// afterwards throws "ReferenceError: window is not defined" as an unhandled
// error that fails the run even though every test passed.
afterEach(async () => {
  await new Promise((resolve) => setTimeout(resolve, 50));
});

const nextImmediate = () =>
  new Promise<void>((resolve) => {
    const immediate = (globalThis as { setImmediate?: (cb: () => void) => void })
      .setImmediate;
    if (immediate) immediate(() => resolve());
    else setTimeout(resolve, 0);
  });

// With sequence.hooks = 'stack' (vitest default), setup's afterAll runs last,
// after every file-local afterEach(cleanup) and afterAll hook, immediately
// before jsdom teardown. Drain both debounce timers and React's setImmediate
// scheduler queue here so no callback can land after `window` is deleted.
// Do not add these extra event-loop turns to afterEach: flushing the React
// scheduler between tests changes antd Form validation timing and makes
// unrelated tests (e.g. SettingsForms) flaky.
afterAll(async () => {
  await new Promise((resolve) => setTimeout(resolve, 50));
  for (let i = 0; i < 5; i++) await nextImmediate();
});

// antd drawers and vxe tables render slowly under jsdom; the 1s default
// waitFor/findBy timeout flakes when the whole suite runs on a loaded machine.
configure({ asyncUtilTimeout: 5000 });

Object.defineProperty(window, 'matchMedia', { writable: true, value: (query: string) => ({ matches: false, media: query, onchange: null, addEventListener: () => undefined, removeEventListener: () => undefined, addListener: () => undefined, removeListener: () => undefined, dispatchEvent: () => false }) });
Object.defineProperty(navigator, 'clipboard', { value: { writeText: async () => undefined } });

// jsdom implements no layout geometry. ProseMirror (the editor engine behind
// Tiptap) asks selection endpoints for getClientRects()/getBoundingClientRect()
// while scrolling the selection into view, which throws on text nodes.
const zeroRect = { bottom: 0, height: 0, left: 0, right: 0, top: 0, width: 0, x: 0, y: 0 } as DOMRect;
for (const proto of [Node.prototype, Range.prototype] as unknown as Array<Record<string, unknown>>) {
  if (typeof proto.getClientRects !== 'function') {
    proto.getClientRects = () => Object.assign([], { item: () => null });
  }
  if (typeof proto.getBoundingClientRect !== 'function') {
    proto.getBoundingClientRect = () => zeroRect;
  }
}

const getComputedStyle = window.getComputedStyle.bind(window);
Object.defineProperty(window, 'getComputedStyle', {
  configurable: true,
  value: (element: Element, pseudoElement?: string | null) => getComputedStyle(element, pseudoElement ? undefined : pseudoElement),
});
