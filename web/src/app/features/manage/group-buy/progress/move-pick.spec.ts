import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { OrderItemStatus as S } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { MovePickComponent } from './move-pick';
import { moveStops } from './progress.store';

const GOODS: Partial<Record<S, number>> = {
  [S.ORDERED]: 5,
  [S.ARRIVED_OVERSEAS]: 2,
  [S.ARRIVED_DOMESTIC]: 3,
};

@Component({
  imports: [MovePickComponent],
  template: `<app-move-pick
    [stops]="stops"
    [from]="from()"
    [to]="to()"
    [moved]="moved()"
    [disabled]="disabled()"
    [note]="note()"
    (fromPicked)="picked.push('from ' + $event)"
    (toPicked)="picked.push('to ' + $event)"
  />`,
})
class HostComponent {
  readonly stops = moveStops((status) => GOODS[status] ?? 0);
  readonly from = signal<S>(S.UNSPECIFIED);
  readonly to = signal<S>(S.UNSPECIFIED);
  readonly moved = signal(5);
  readonly disabled = signal(false);
  readonly note = signal('');
  readonly picked: string[] = [];
}

function setup(from: S = S.UNSPECIFIED, to: S = S.UNSPECIFIED) {
  const fixture = TestBed.createComponent(HostComponent);
  fixture.componentInstance.from.set(from);
  fixture.componentInstance.to.set(to);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const text = (n: Element | null) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  const stop = (status: S) =>
    el.querySelector(`.rail [data-status="${status}"]`) as HTMLButtonElement;
  return {
    fixture,
    host: fixture.componentInstance,
    el,
    stop,
    stops: () => Array.from(el.querySelectorAll<HTMLButtonElement>('.rail button')),
    say: () => text(el.querySelector('[data-testid="move-say"]')),
    targets: () => Array.from(el.querySelectorAll<HTMLButtonElement>('.seg button')),
    text,
  };
}

describe('MovePickComponent', () => {
  it('asks for a start first: only stops that hold goods can be pressed', () => {
    const { host, stops, stop, say, targets } = setup();
    expect(say()).toBe('先點有貨的那個狀態');
    expect(
      stops().map((b) => `${b.getAttribute('aria-label')}${b.disabled ? '（不能按）' : ''}`),
    ).toEqual([
      '未下單，0 件（不能按）',
      '改成起點：下單完成，5 件',
      '改成起點：海外抵達，2 件',
      '海外發送，0 件（不能按）',
      '改成起點：國內抵達，3 件',
      '發送完成，0 件（不能按）',
    ]);
    // 改成 has nothing to offer before there is a start.
    expect(targets()).toEqual([]);
    stop(S.ORDERED).click();
    expect(host.picked).toEqual([`from ${S.ORDERED}`]);
  });

  it('says the move, lights the way to the end and lists what the goods can become', () => {
    const { host, stop, say, targets, text, el } = setup(S.ORDERED, S.SHIPPED_OVERSEAS);
    expect(say()).toBe('把 下單完成 的 5 件，改成 海外發送');
    expect(stop(S.ORDERED).getAttribute('aria-label')).toBe('起點：下單完成，5 件');
    expect(stop(S.ORDERED).getAttribute('aria-pressed')).toBe('true');
    expect(stop(S.SHIPPED_OVERSEAS).getAttribute('aria-label')).toBe('終點：海外發送，0 件');
    expect(
      Array.from(el.querySelectorAll('.rail .lit')).map((b) => b.getAttribute('data-status')),
    ).toEqual([String(S.ARRIVED_OVERSEAS), String(S.SHIPPED_OVERSEAS)]);
    expect(
      targets().map((b) => `${text(b)}${b.getAttribute('aria-pressed') === 'true' ? '＊' : ''}`),
    ).toEqual(['海外抵達', '海外發送＊', '國內抵達', '失敗']);
    // 未下單 is behind the start and 發送完成 is never an end.
    expect(stop(S.UNORDERED).disabled).toBe(true);
    expect(stop(S.DELIVERED).disabled).toBe(true);
    // Pressing the start or the end again changes nothing.
    stop(S.ORDERED).click();
    stop(S.SHIPPED_OVERSEAS).click();
    expect(host.picked).toEqual([]);
    // A later stop that holds goods becomes the start; 改成 chooses it as the end.
    stop(S.ARRIVED_OVERSEAS).click();
    targets()[0].click();
    targets()[3].click();
    expect(host.picked).toEqual([
      `from ${S.ARRIVED_OVERSEAS}`,
      `to ${S.ARRIVED_OVERSEAS}`,
      `to ${S.FAILED}`,
    ]);
  });

  it('takes a later stop with no goods as the end when it is pressed', () => {
    const { host, stop } = setup(S.ARRIVED_OVERSEAS, S.ARRIVED_DOMESTIC);
    expect(stop(S.SHIPPED_OVERSEAS).getAttribute('aria-label')).toBe('改成終點：海外發送，0 件');
    stop(S.SHIPPED_OVERSEAS).click();
    expect(host.picked).toEqual([`to ${S.SHIPPED_OVERSEAS}`]);
  });

  it('lights no way when the goods are failed', () => {
    const { say, el, targets } = setup(S.ORDERED, S.FAILED);
    expect(say()).toBe('把 下單完成 的 5 件，改成 失敗');
    expect(el.querySelector('.say .bad')?.textContent).toBe('失敗');
    expect(el.querySelectorAll('.rail .lit').length).toBe(0);
    expect(targets().at(-1)?.getAttribute('aria-pressed')).toBe('true');
  });

  it('offers only 失敗 from 國內抵達, chosen by nobody yet', () => {
    const { say, targets, text } = setup(S.ARRIVED_DOMESTIC);
    expect(say()).toBe('國內抵達的貨要到「訂單」裡交給人，這裡只能改成失敗');
    expect(targets().map((b) => `${text(b)} ${b.getAttribute('aria-pressed')}`)).toEqual([
      '失敗 false',
    ]);
  });

  it('can be turned off, with a note in place of the sentence', () => {
    const { host, fixture, stops, say, targets } = setup(S.ORDERED, S.ARRIVED_OVERSEAS);
    host.disabled.set(true);
    fixture.detectChanges();
    expect(targets().every((b) => b.disabled)).toBe(true);
    // The start and the end stay lit; no other stop can be pressed.
    expect(
      stops()
        .filter((b) => !b.disabled)
        .map((b) => b.getAttribute('aria-label')),
    ).toEqual(['起點：下單完成，5 件', '終點：海外抵達，2 件']);
    stops().forEach((b) => b.click());
    expect(host.picked).toEqual([]);
    host.from.set(S.UNSPECIFIED);
    host.to.set(S.UNSPECIFIED);
    host.note.set('目前沒有可以推進的商品');
    fixture.detectChanges();
    expect(say()).toBe('目前沒有可以推進的商品');
    expect(stops().every((b) => b.disabled)).toBe(true);
  });
});
