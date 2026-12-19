import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { Theme, THEME_KEY } from './theme';

/** The device's own setting, with a way to change it while the page is open. */
function stubDevice(dark: boolean) {
  const listeners: (() => void)[] = [];
  const query = {
    matches: dark,
    addEventListener: (_: string, listener: () => void) => listeners.push(listener),
  };
  vi.stubGlobal('matchMedia', () => query);
  return {
    turn(to: boolean) {
      query.matches = to;
      for (const listener of listeners) listener();
    },
  };
}

const shown = () => document.documentElement.dataset['theme'];

function start(): Theme {
  const theme = TestBed.inject(Theme);
  theme.start();
  return theme;
}

describe('Theme', () => {
  beforeEach(() => {
    localStorage.removeItem(THEME_KEY);
    delete document.documentElement.dataset['theme'];
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.removeItem(THEME_KEY);
    delete document.documentElement.dataset['theme'];
  });

  it('follows the device when nothing was chosen', () => {
    stubDevice(true);
    const theme = start();
    expect(theme.choice()).toBe('system');
    expect(shown()).toBe('dark');
  });

  it('is light on a device set to light', () => {
    stubDevice(false);
    start();
    expect(shown()).toBe('light');
  });

  it('changes with the device while following it', () => {
    const device = stubDevice(false);
    start();
    device.turn(true);
    expect(shown()).toBe('dark');
    device.turn(false);
    expect(shown()).toBe('light');
  });

  it('uses the choice kept on this device over the device setting', () => {
    localStorage.setItem(THEME_KEY, 'light');
    stubDevice(true);
    const theme = start();
    expect(theme.choice()).toBe('light');
    expect(shown()).toBe('light');
  });

  it('keeps a fixed choice when the device changes', () => {
    const device = stubDevice(false);
    const theme = start();
    theme.choose('dark');
    device.turn(false);
    expect(shown()).toBe('dark');
  });

  it('changes at once when chosen, and keeps the choice on this device', () => {
    stubDevice(false);
    const theme = start();
    theme.choose('dark');
    expect(shown()).toBe('dark');
    expect(theme.choice()).toBe('dark');
    expect(localStorage.getItem(THEME_KEY)).toBe('dark');
  });

  it('goes back to the device setting and forgets the choice on 跟隨系統', () => {
    localStorage.setItem(THEME_KEY, 'light');
    stubDevice(true);
    const theme = start();
    theme.choose('system');
    expect(shown()).toBe('dark');
    expect(localStorage.getItem(THEME_KEY)).toBeNull();
  });

  it('treats a kept value it does not know as following the device', () => {
    localStorage.setItem(THEME_KEY, 'sepia');
    stubDevice(true);
    const theme = start();
    expect(theme.choice()).toBe('system');
    expect(shown()).toBe('dark');
  });

  it('still changes the page when the choice cannot be kept', () => {
    stubDevice(false);
    const theme = start();
    const blocked = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked');
    });
    theme.choose('dark');
    blocked.mockRestore();
    expect(shown()).toBe('dark');
  });
});
