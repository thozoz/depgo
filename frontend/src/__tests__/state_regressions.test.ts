import { describe, it, expect, beforeEach } from 'vitest';
import { t, setLanguage } from '../utils/i18n';
import { copyText } from '../utils/clipboard';

describe('i18n interpolation safety', () => {
  beforeEach(() => {
    setLanguage('tr');
  });

  it('inserts file names containing dollar replacement patterns literally', () => {
    const out = t('files.selected_count', { count: 1 });
    expect(out).toBe('1 öğe seçildi');

    const name = 'a$&b.txt';
    const label = t('delete.single_confirm', { name, type: 'dosya' });
    expect(label).toContain('a$&b.txt');
    expect(label).not.toContain('{name}');
  });
});

describe('clipboard helper', () => {
  it('returns false instead of throwing when both clipboard APIs fail', async () => {
    const originalNavigator = globalThis.navigator;
    const originalDocument = globalThis.document;
    Object.defineProperty(globalThis, 'navigator', {
      configurable: true,
      value: {},
    });
    (globalThis as any).document = {
      createElement: () => ({
        value: '',
        style: {},
        focus: () => {},
        select: () => {},
        remove: () => {},
      }),
      body: { appendChild: () => {} },
      execCommand: () => false,
    };
    const ok = await copyText('secret');
    expect(ok).toBe(false);
    Object.defineProperty(globalThis, 'navigator', { configurable: true, value: originalNavigator });
    globalThis.document = originalDocument;
  });
});
