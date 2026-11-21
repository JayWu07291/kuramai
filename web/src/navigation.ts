export type HistoryPort = {
  readonly state: unknown;
  pushState(state: unknown, unused: string, url: string): void;
  replaceState(state: unknown, unused: string, url: string): void;
  back(): void;
};

export type Navigator = {
  to(path: string, state?: object): void;
  back(fallback: string): void;
};

const depthOf = (state: unknown): number => {
  const depth = (state as { depth?: unknown } | null)?.depth;
  return typeof depth === "number" ? depth : 0;
};

export function createNavigator(history: HistoryPort, onChange: () => void): Navigator {
  return {
    to(path, state) {
      history.pushState({ ...state, depth: depthOf(history.state) + 1 }, "", path);
      onChange();
    },
    back(fallback) {
      if (depthOf(history.state) > 0) return history.back();
      history.replaceState({ depth: 0 }, "", fallback);
      onChange();
    },
  };
}
