type KatexModule = typeof import('katex');

let katexInstance: KatexModule | null = null;
let katexPromise: Promise<KatexModule> | null = null;

export function getLoadedKatex(): KatexModule | null {
  return katexInstance;
}

export function loadKatex(): Promise<KatexModule> {
  if (katexInstance) return Promise.resolve(katexInstance);
  if (!katexPromise) {
    katexPromise = Promise.all([
      import('katex'),
      import('katex/dist/katex.min.css'),
    ]).then(([mod]) => {
      const resolved = (mod.default ?? mod) as KatexModule;
      katexInstance = resolved;
      return resolved;
    });
  }
  return katexPromise;
}
