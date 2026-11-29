import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
  LOCALE_STORAGE_KEY,
  getLocale,
  setLocale,
  t,
  toggleLocale,
  translations,
  type TranslationKey,
} from './i18n';

function extractPlaceholders(str: string): string[] {
  const matches = str.match(/\{(\w+)\}/g) || [];
  return [...new Set(matches)].sort();
}

describe('i18n bilingual dictionaries & locale switching', () => {
  const originalLocale = getLocale();
  const originalWindow = globalThis.window;
  const originalDocument = globalThis.document;

  beforeEach(() => {
    setLocale('zh-CN');
  });

  afterEach(() => {
    globalThis.window = originalWindow;
    globalThis.document = originalDocument;
    setLocale(originalLocale);
  });

  it('maintains 100% key parity and matching interpolation variables between zh-CN and en', () => {
    const zhKeys = Object.keys(translations['zh-CN']).sort();
    const enKeys = Object.keys(translations.en).sort();

    expect(zhKeys.length).toBeGreaterThan(100);
    expect(enKeys).toEqual(zhKeys);

    for (const key of zhKeys as TranslationKey[]) {
      const zhVal = translations['zh-CN'][key];
      const enVal = translations.en[key];
      expect(typeof zhVal).toBe('string');
      expect(typeof enVal).toBe('string');
      expect(zhVal.trim().length, `empty zh-CN value for ${key}`).toBeGreaterThan(0);
      expect(enVal.trim().length, `empty en value for ${key}`).toBeGreaterThan(0);
      expect(
        extractPlaceholders(enVal),
        `placeholder mismatch for key "${key}"`,
      ).toEqual(extractPlaceholders(zhVal));
    }
  });

  it('interpolates variables accurately in both locales', () => {
    setLocale('zh-CN');
    expect(t('settings.general.cleanupResult', { count: 4, size: '2.5 MB' })).toContain('4');
    expect(t('settings.general.cleanupResult', { count: 4, size: '2.5 MB' })).toContain('2.5 MB');

    setLocale('en');
    expect(t('settings.general.cleanupResult', { count: 4, size: '2.5 MB' })).toBe(
      'Cleaned 4 orphan asset(s), freed 2.5 MB',
    );
    expect(t('trash.titleCount', { count: 3 })).toBe('Trash (3)');
  });

  it('switches locales via setLocale/toggleLocale and persists to localStorage and document.lang', () => {
    const storage = new Map<string, string>();
    const docEl = { lang: '' };
    // Provide lightweight window/document stubs in node vitest environment
    (globalThis as unknown as { window: unknown }).window = {
      localStorage: {
        getItem: (k: string) => storage.get(k) ?? null,
        setItem: (k: string, v: string) => storage.set(k, v),
      },
    };
    (globalThis as unknown as { document: unknown }).document = {
      documentElement: docEl,
    };

    setLocale('en');
    expect(getLocale()).toBe('en');
    expect(storage.get(LOCALE_STORAGE_KEY)).toBe('en');
    expect(docEl.lang).toBe('en');
    expect(t('sidebar.newPage')).toBe('New Page');

    const toggled = toggleLocale();
    expect(toggled).toBe('zh-CN');
    expect(getLocale()).toBe('zh-CN');
    expect(storage.get(LOCALE_STORAGE_KEY)).toBe('zh-CN');
    expect(docEl.lang).toBe('zh-CN');
    expect(t('sidebar.newPage')).toBe('新建页面');
  });
});
