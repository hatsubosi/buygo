import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from 'vitest';
import { LoginOptionsService, safeRedirect } from './login-options.service';

describe('LoginOptionsService', () => {
  let fetchMock: Mock<typeof fetch>;
  const reply = (body: unknown, status = 200) =>
    fetchMock.mockResolvedValue(new Response(JSON.stringify(body), { status }));

  beforeEach(() => {
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
  });
  afterEach(() => vi.unstubAllGlobals());

  it('reads the enabled providers and the dev-login flag, dropping unknown names', async () => {
    reply({ providers: ['discord', 'github', 'google'], dev_login: true });
    const options = await TestBed.inject(LoginOptionsService).load();
    expect(options).toEqual({ providers: ['discord', 'google'], devLogin: true });
    expect(fetchMock.mock.calls[0][0]).toBe('/auth/providers');
  });

  it('rejects when the server answers with an error', async () => {
    reply({}, 500);
    await expect(TestBed.inject(LoginOptionsService).load()).rejects.toThrow();
  });

  it('POSTs the link request and returns the provider url', async () => {
    reply({ url: 'https://provider.example/auth' });
    const url = await TestBed.inject(LoginOptionsService).startLink('line');
    expect(url).toBe('https://provider.example/auth');
    expect(fetchMock.mock.calls[0][0]).toBe('/auth/line/link');
    expect(fetchMock.mock.calls[0][1]).toMatchObject({ method: 'POST' });
  });

  it('refuses a link answer without a url', async () => {
    reply({});
    await expect(TestBed.inject(LoginOptionsService).startLink('line')).rejects.toThrow();
  });
});

describe('safeRedirect', () => {
  it('keeps in-site paths and turns everything else into /', () => {
    expect(safeRedirect('/groupbuy/1?x=2')).toBe('/groupbuy/1?x=2');
    for (const bad of [
      null,
      '',
      'https://evil.example',
      '//evil.example',
      '/a//b',
      '/a\\b',
      '/a\nb',
    ]) {
      expect(safeRedirect(bad)).toBe('/');
    }
  });
});
