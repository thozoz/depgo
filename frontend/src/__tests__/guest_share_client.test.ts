import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import {
  publicShareApi,
  setStoredToken,
  setShareToken,
  clearShareToken,
  setOnAuthFailure,
} from '../api/client';

describe('public share API does not touch admin auth state', () => {
  const originalFetch = globalThis.fetch;

  beforeEach(() => {
    setStoredToken('admin-jwt-token');
    setShareToken('locked-share', 'expired-share-token');
    clearShareToken('fresh-share');
    setOnAuthFailure(null);
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    vi.restoreAllMocks();
    setStoredToken(null);
    clearShareToken('locked-share');
    setOnAuthFailure(null);
  });

  it('does not send the admin Authorization header on public share calls', async () => {
    const calls: Array<{ url: string; headers: Headers }> = [];
    globalThis.fetch = vi.fn().mockImplementation((url: string, opts: RequestInit) => {
      calls.push({ url: String(url), headers: new Headers(opts.headers) });
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ code: 200, message: 'success', data: { content: [], total: 0, page: 1, per_page: 100, has_more: false, pages_total: 0 } }),
      });
    });

    await publicShareApi.list('fresh-share', '/');
    expect(calls.length).toBe(1);
    expect(calls[0].headers.get('Authorization')).toBeNull();
    expect(calls[0].headers.get('X-Share-Token')).toBeNull();
  });

  it('keeps the admin token and does not fire auth-failure on a public 401', async () => {
    const onAuthFailure = vi.fn();
    setOnAuthFailure(onAuthFailure);
    globalThis.fetch = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: () => Promise.resolve({ code: 401, message: 'share password required', data: null }),
    });

    await expect(publicShareApi.list('fresh-share', '/')).rejects.toMatchObject({ code: 401 });
    expect(onAuthFailure).not.toHaveBeenCalled();
    // The admin token is still present: a subsequent admin API call would carry it.
    const calls: Array<Headers> = [];
    globalThis.fetch = vi.fn().mockImplementation((_url: string, opts: RequestInit) => {
      calls.push(new Headers(opts.headers));
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ code: 200, message: 'success', data: {} }),
      });
    });
    const { authApi } = await import('../api/client');
    await authApi.me();
    expect(calls[0].get('Authorization')).toBe('admin-jwt-token');
  });
});
