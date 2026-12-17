// jsdom does not implement matchMedia or ResizeObserver; the sidebar, the theme
// provider and Radix popper (tooltips, dropdowns) use them.
// Tests drive the "dark" preference through window.__prefersDark.
declare global {
  interface Window {
    __prefersDark?: boolean;
  }
}

window.matchMedia = (query: string): MediaQueryList =>
  ({
    matches: query.includes("prefers-color-scheme: dark")
      ? !!window.__prefersDark
      : false,
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  }) as MediaQueryList;

globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

export {};
