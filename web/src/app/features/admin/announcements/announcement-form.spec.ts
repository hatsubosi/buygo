import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { timestampDate, timestampFromDate } from '@bufbuild/protobuf/wkt';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { type Announcement, AnnouncementSchema } from '../../../core/api/gen/buygo/v1/user_pb';
import { AnnouncementFormComponent } from './announcement-form';
import type { AnnouncementPayload } from './announcement-view';

const NOW = new Date('2026-12-12T02:07:30Z'); // 10:07 in Taipei

type Run = (payload: AnnouncementPayload, editing: Announcement | null) => Promise<void>;

const stored = create(AnnouncementSchema, {
  id: 'a1',
  title: '12/1 起轉帳帳號更換',
  body: '第一行\n第二行',
  pinned: true,
  startsAt: timestampFromDate(new Date('2026-12-12T02:00:45.123Z')),
  endsAt: timestampFromDate(new Date('2026-12-20T02:00:30.500Z')),
});

async function setup(announcement: Announcement | null = null, run?: Run) {
  const runFn = vi.fn<Run>(run ?? (() => Promise.resolve()));
  const fixture = TestBed.createComponent(AnnouncementFormComponent);
  fixture.componentRef.setInput('announcement', announcement);
  fixture.componentRef.setInput('run', runFn);
  const saved = vi.fn();
  const cancelled = vi.fn();
  fixture.componentInstance.saved.subscribe(saved);
  fixture.componentInstance.cancelled.subscribe(cancelled);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement, run: runFn, saved, cancelled };
}

const field = (el: HTMLElement, name: string) =>
  el.querySelector<HTMLInputElement | HTMLTextAreaElement>(`[data-field="${name}"]`)!;

function type(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

const button = (el: HTMLElement, text: string) =>
  Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);

/** 加上結束顯示時間: the optional end time shows only once it is added or has a value. */
function addEnds(fixture: ComponentFixture<unknown>, el: HTMLElement) {
  el.querySelector<HTMLButtonElement>('button[uiAdd]')!.click();
  fixture.detectChanges();
}

async function press(fixture: ComponentFixture<unknown>, el: HTMLElement, text: string) {
  button(el, text)!.click();
  await fixture.whenStable();
  fixture.detectChanges();
}

describe('AnnouncementFormComponent', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(NOW);
  });
  afterEach(() => vi.useRealTimers());

  it('creating: empty, starts at the current minute, 發佈, no 取消', async () => {
    const { fixture, el } = await setup();
    expect(el.querySelector('h2')?.textContent).toBe('新增公告');
    expect(field(el, 'title').value).toBe('');
    expect(field(el, 'startsAt').value).toBe('2026-12-12T10:07');
    // The end time is optional: it sits behind 加上 until it is added.
    expect(field(el, 'endsAt')).toBeNull();
    expect(el.querySelector('button[uiAdd]')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      '+加上結束顯示時間 不加就一直顯示',
    );
    addEnds(fixture, el);
    expect(field(el, 'endsAt').value).toBe('');
    expect(el.querySelector('button[uiAdd]')).toBeNull();
    expect(el.querySelector<HTMLInputElement>('input[type=checkbox]')!.checked).toBe(false);
    // Both times are named in full, like the button that adds the second.
    const labels = [...el.querySelectorAll('ui-field label')].map((l) =>
      l.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(labels).toContain('開始顯示時間');
    expect(labels.some((l) => l?.startsWith('結束顯示時間'))).toBe(true);
    expect(el.textContent).toContain('不填就一直顯示');
    expect(button(el, '發佈')).toBeDefined();
    expect(button(el, '取消')).toBeUndefined();
  });

  it('can leave out its own heading (a sheet has the frame title)', async () => {
    const f = TestBed.createComponent(AnnouncementFormComponent);
    f.componentRef.setInput('run', vi.fn());
    f.componentRef.setInput('heading', false);
    f.detectChanges();
    expect(f.nativeElement.querySelector('h2')).toBeNull();
  });

  it('a whitespace-only title is refused at the field, nothing is sent, the title has the focus', async () => {
    const { fixture, el, run } = await setup();
    document.body.append(el);
    type(field(el, 'title'), '   ');
    await press(fixture, el, '發佈');
    expect(run).not.toHaveBeenCalled();
    expect(el.textContent).toContain('請填寫標題');
    expect(field(el, 'title').getAttribute('aria-invalid')).toBe('true');
    expect(document.activeElement).toBe(field(el, 'title'));
    el.remove();
  });

  it('shows the field error when the user leaves the field, not while typing', async () => {
    const { fixture, el } = await setup();
    type(field(el, 'title'), '  ');
    fixture.detectChanges();
    expect(el.textContent).not.toContain('請填寫標題');
    field(el, 'title').dispatchEvent(new Event('blur'));
    fixture.detectChanges();
    expect(el.textContent).toContain('請填寫標題');
  });

  it('refuses an end equal to the start, and a title of 101 characters', async () => {
    const { fixture, el, run } = await setup();
    type(field(el, 'title'), '字'.repeat(101));
    addEnds(fixture, el);
    type(field(el, 'endsAt'), '2026-12-12T10:07');
    await press(fixture, el, '發佈');
    expect(run).not.toHaveBeenCalled();
    expect(el.textContent).toContain('標題最多 100 字');
    expect(el.textContent).toContain('結束時間要晚於開始時間');
  });

  it('refuses a body of 5,001 characters', async () => {
    const { fixture, el, run } = await setup();
    type(field(el, 'title'), '標題');
    type(field(el, 'body'), '字'.repeat(5001));
    await press(fixture, el, '發佈');
    expect(run).not.toHaveBeenCalled();
    expect(el.textContent).toContain('內文最多 5,000 字');
  });

  it('publishes the typed values, then goes back to an empty form', async () => {
    const { fixture, el, run, saved } = await setup();
    type(field(el, 'title'), '  新公告 ');
    type(field(el, 'body'), '內文\n第二行');
    addEnds(fixture, el);
    type(field(el, 'endsAt'), '2026-12-13T10:00');
    el.querySelector<HTMLInputElement>('input[type=checkbox]')!.click();
    await press(fixture, el, '發佈');

    expect(run).toHaveBeenCalledTimes(1);
    const [payload, editing] = run.mock.calls[0];
    expect(editing).toBeNull();
    expect(payload).toMatchObject({ title: '新公告', body: '內文\n第二行', pinned: true });
    expect(timestampDate(payload.startsAt).toISOString()).toBe('2026-12-12T02:07:00.000Z');
    expect(timestampDate(payload.endsAt!).toISOString()).toBe('2026-12-13T02:00:00.000Z');
    expect(saved).toHaveBeenCalledTimes(1);
    expect(field(el, 'title').value).toBe('');
    expect(field(el, 'endsAt')).toBeNull();
    expect(el.textContent).not.toContain('請填寫標題');
  });

  it('editing: prefills every field, 儲存 and 取消, heading 編輯公告', async () => {
    const { el, cancelled, fixture } = await setup(stored);
    expect(el.querySelector('h2')?.textContent).toBe('編輯公告');
    expect(field(el, 'title').value).toBe('12/1 起轉帳帳號更換');
    expect(field(el, 'body').value).toBe('第一行\n第二行');
    expect(field(el, 'startsAt').value).toBe('2026-12-12T10:00');
    expect(field(el, 'endsAt').value).toBe('2026-12-20T10:00');
    expect(el.querySelector<HTMLInputElement>('input[type=checkbox]')!.checked).toBe(true);
    expect(button(el, '發佈')).toBeUndefined();
    await press(fixture, el, '取消');
    expect(cancelled).toHaveBeenCalledTimes(1);
  });

  it('editing: times the user did not touch go back as the original timestamps', async () => {
    const { fixture, el, run } = await setup(stored);
    type(field(el, 'title'), '改過的標題');
    await press(fixture, el, '儲存');
    const [payload, editing] = run.mock.calls[0];
    expect(editing).toBe(stored);
    expect(payload.title).toBe('改過的標題');
    expect(payload.startsAt).toBe(stored.startsAt);
    expect(payload.endsAt).toBe(stored.endsAt);
  });

  it('editing: a time the user changed is read from the field', async () => {
    const { fixture, el, run } = await setup(stored);
    type(field(el, 'endsAt'), '2026-12-25T18:30');
    await press(fixture, el, '儲存');
    const [payload] = run.mock.calls[0];
    expect(payload.startsAt).toBe(stored.startsAt);
    expect(timestampDate(payload.endsAt!).toISOString()).toBe('2026-12-25T10:30:00.000Z');
  });

  it('editing: clearing the end sends no end', async () => {
    const { fixture, el, run } = await setup(stored);
    type(field(el, 'endsAt'), '');
    await press(fixture, el, '儲存');
    expect(run.mock.calls[0][0].endsAt).toBeUndefined();
  });

  it('a server error shows beside the button and keeps what was typed', async () => {
    const { fixture, el, run, saved } = await setup(null, () =>
      Promise.reject(new Error('連不上伺服器，請再試一次')),
    );
    type(field(el, 'title'), '要發佈的');
    type(field(el, 'body'), '內文');
    await press(fixture, el, '發佈');
    expect(run).toHaveBeenCalledTimes(1);
    const alert = el.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain('連不上伺服器，請再試一次');
    expect(field(el, 'title').value).toBe('要發佈的');
    expect(field(el, 'body').value).toBe('內文');
    expect(saved).not.toHaveBeenCalled();
    expect(button(el, '發佈')!.disabled).toBe(false);
  });

  it('keeps the button busy until the request is back, and sends once', async () => {
    let finish: () => void = () => undefined;
    const { fixture, el, run } = await setup(
      null,
      () => new Promise<void>((resolve) => (finish = resolve)),
    );
    type(field(el, 'title'), '標題');
    button(el, '發佈')!.click();
    button(el, '發佈')!.click();
    fixture.detectChanges();
    expect(button(el, '發佈')!.disabled).toBe(true);
    expect(run).toHaveBeenCalledTimes(1);
    finish();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(button(el, '發佈')!.disabled).toBe(false);
  });

  it('knows when there is typed input to lose', async () => {
    const { fixture, el } = await setup(stored);
    const form = fixture.componentInstance;
    expect(form.dirty()).toBe(false);
    type(field(el, 'title'), '改了');
    expect(form.dirty()).toBe(true);
    type(field(el, 'title'), stored.title);
    expect(form.dirty()).toBe(false);
  });

  it('a new announcement with only the default start is not dirty', async () => {
    const { fixture, el } = await setup();
    expect(fixture.componentInstance.dirty()).toBe(false);
    type(field(el, 'body'), '寫了一點');
    expect(fixture.componentInstance.dirty()).toBe(true);
  });

  it('shows another announcement when the input changes, dropping the old input', async () => {
    const { fixture, el } = await setup(stored);
    type(field(el, 'title'), '改到一半');
    const other = create(AnnouncementSchema, {
      id: 'a2',
      title: '另一則',
      startsAt: timestampFromDate(new Date('2026-12-01T00:00:00Z')),
    });
    fixture.componentRef.setInput('announcement', other);
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(field(el, 'title').value).toBe('另一則');
    expect(field(el, 'endsAt')).toBeNull();
    expect(fixture.componentInstance.dirty()).toBe(false);
    fixture.componentRef.setInput('announcement', null);
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(field(el, 'title').value).toBe('');
    expect(el.querySelector('h2')?.textContent).toBe('新增公告');
  });

  it('offers 刪除 only while editing, and says so through removed', async () => {
    const created = await setup();
    expect(button(created.el, '刪除')).toBeUndefined();
    const { fixture, el } = await setup(stored);
    const removed = vi.fn();
    fixture.componentInstance.removed.subscribe(removed);
    expect(button(el, '刪除')!.classList.contains('ui-btn--text-danger')).toBe(true);
    button(el, '刪除')!.click();
    expect(removed).toHaveBeenCalledTimes(1);
  });

  it('shows the typed text as text, never as markup', async () => {
    const { el } = await setup(
      create(AnnouncementSchema, {
        id: 'x',
        title: '<b>粗</b>',
        startsAt: timestampFromDate(NOW),
      }),
    );
    expect(field(el, 'title').value).toBe('<b>粗</b>');
    expect(el.querySelector('b')).toBeNull();
  });
});
