import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiSettings, type UiSettingsGroup } from './settings';

@Component({
  imports: [UiSettings],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ui-settings label="設定的目錄" [groups]="groups()" (go)="asked.set($event)">
      <section id="status">狀態與截止</section>
      <h3 uiSettingsGroup>錢與取貨</h3>
      <section id="pay">收款</section>
    </ui-settings>
  `,
})
class Host {
  readonly groups = signal<UiSettingsGroup[]>([
    { name: '', items: [{ id: 'status', label: '狀態與截止' }] },
    {
      name: '錢與取貨',
      items: [
        { id: 'price', label: '價格換算' },
        { id: 'pay', label: '收款', changed: true },
      ],
    },
  ]);
  readonly asked = signal('');
}

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const lines = () => Array.from(el.querySelectorAll<HTMLButtonElement>('nav button'));
  return { fixture, el, lines };
}

describe('UiSettings', () => {
  it('lists every part in the index, under the name of its group', () => {
    const { el, lines } = setup();
    expect(el.querySelector('nav')?.getAttribute('aria-label')).toBe('設定的目錄');
    expect(lines().map((b) => b.textContent?.trim().split(/\s+/)[0])).toEqual([
      '狀態與截止',
      '價格換算',
      '收款',
    ]);
    const lists = Array.from(el.querySelectorAll('nav ul'));
    expect(lists.map((l) => l.getAttribute('aria-label'))).toEqual([null, '錢與取貨']);
    expect(el.querySelector('nav p')?.textContent).toBe('錢與取貨');
  });

  it('marks a changed part, in words too', () => {
    const { lines } = setup();
    expect(lines().map((b) => b.classList.contains('is-changed'))).toEqual([false, false, true]);
    expect(lines()[2].querySelector('.sr-only')?.textContent).toBe('（改過）');
    expect(lines()[1].querySelector('.sr-only')).toBeNull();
  });

  it('tells the page which part a line asks for', () => {
    const { fixture, lines } = setup();
    lines()[2].click();
    expect(fixture.componentInstance.asked()).toBe('pay');
  });

  it('keeps the parts the page gives it, in order', () => {
    const { el } = setup();
    const parts = el.querySelector('.ui-settings__parts');
    expect(Array.from(parts?.children ?? []).map((c) => c.textContent)).toEqual([
      '狀態與截止',
      '錢與取貨',
      '收款',
    ]);
  });
});
