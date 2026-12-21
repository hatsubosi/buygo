import { afterEach, describe, expect, it } from 'vitest';
import { tokenMs } from './motion';

describe('tokenMs', () => {
  afterEach(() => document.documentElement.style.removeProperty('--t-slow'));

  it('reads a duration token in ms or s, and 0 when it is not set', () => {
    const el = document.documentElement;
    expect(tokenMs(el, '--t-slow')).toBe(0);
    el.style.setProperty('--t-slow', '320ms');
    expect(tokenMs(el, '--t-slow')).toBe(320);
    el.style.setProperty('--t-slow', '0.32s');
    expect(tokenMs(el, '--t-slow')).toBe(320);
  });
});
