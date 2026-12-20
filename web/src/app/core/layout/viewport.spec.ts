import { DOCUMENT } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { Viewport } from './viewport';

/** A window whose media queries the test answers and changes. */
function fakeView(answers: Record<string, boolean>) {
  const lists = new Map<string, { matches: boolean; fire: () => void }>();
  const matchMedia = (query: string) => {
    let listener = () => {};
    const list = {
      matches: answers[query] ?? false,
      addEventListener: (_: string, fn: () => void) => (listener = fn),
      fire: () => listener(),
    };
    lists.set(query, list);
    return list;
  };
  return { view: { matchMedia }, lists };
}

describe('Viewport', () => {
  it('follows the width and the wish for less motion as they change', () => {
    const { view, lists } = fakeView({ '(min-width: 900px)': true });
    TestBed.configureTestingModule({
      providers: [{ provide: DOCUMENT, useValue: { defaultView: view } }],
    });
    const viewport = TestBed.inject(Viewport);
    expect(viewport.wide()).toBe(true);
    expect(viewport.calm()).toBe(false);
    const wide = lists.get('(min-width: 900px)');
    const calm = lists.get('(prefers-reduced-motion: reduce)');
    if (!wide || !calm) throw new Error('queries not asked');
    wide.matches = false;
    wide.fire();
    calm.matches = true;
    calm.fire();
    expect(viewport.wide()).toBe(false);
    expect(viewport.calm()).toBe(true);
  });

  it('is narrow and not calm where there is no matchMedia', () => {
    TestBed.configureTestingModule({
      providers: [{ provide: DOCUMENT, useValue: { defaultView: {} } }],
    });
    const viewport = TestBed.inject(Viewport);
    expect(viewport.wide()).toBe(false);
    expect(viewport.calm()).toBe(false);
  });
});
