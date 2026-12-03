export type Baseline = Record<string, string[]>;
export type Found<T> = Record<string, T[]>;

function without(from: string[], remove: string[]): string[] {
  const left = [...from];
  for (const hash of remove) {
    const at = left.indexOf(hash);
    if (at >= 0) left.splice(at, 1);
  }
  return left;
}

export function ratchet<T>(fingerprint: (item: T) => string) {
  function compare(baseline: Baseline, current: Found<T>) {
    const added: Found<T> = {};
    const removed: Record<string, number> = {};
    for (const file of new Set([...Object.keys(baseline), ...Object.keys(current)])) {
      let budget = [...(baseline[file] ?? [])];
      const extra = (current[file] ?? []).filter((item) => {
        const hash = fingerprint(item);
        if (!budget.includes(hash)) return true;
        budget = without(budget, [hash]);
        return false;
      });
      if (extra.length > 0) added[file] = extra;
      if (budget.length > 0) removed[file] = budget.length;
    }
    return { added, removed };
  }

  function lowered(baseline: Baseline, current: Found<T>): Baseline {
    const next: Baseline = {};
    for (const file of Object.keys(baseline).sort()) {
      const hashes = (current[file] ?? []).map(fingerprint);
      const kept = without(baseline[file], without(baseline[file], hashes)).sort();
      if (kept.length > 0) next[file] = kept;
    }
    return next;
  }

  function baselineFrom(current: Found<T>): Baseline {
    return Object.fromEntries(
      Object.keys(current)
        .sort()
        .map((file) => [file, current[file].map(fingerprint).sort()]),
    );
  }

  return { compare, lowered, baselineFrom };
}

export function scanFiles<T>(files: string[], read: (f: string) => string, find: (file: string, source: string) => T[]): Found<T> {
  const found: Found<T> = {};
  for (const file of files) {
    let source: string;
    try {
      source = read(file);
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === "ENOENT") continue;
      throw err;
    }
    const items = find(file, source);
    if (items.length > 0) found[file] = items;
  }
  return found;
}

export const formatBaseline = (baseline: Baseline) =>
  Object.keys(baseline).length === 0
    ? "{}\n"
    : `{\n${Object.entries(baseline)
        .map(([file, hashes]) => `  ${JSON.stringify(file)}: ${JSON.stringify(hashes)}`)
        .join(",\n")}\n}\n`;

export const total = (baseline: Baseline) => Object.values(baseline).reduce((n, hashes) => n + hashes.length, 0);
