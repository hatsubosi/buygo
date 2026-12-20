import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { provideRouter, Router, RouterOutlet } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { EventSchema, EventSettingsSchema } from '../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../core/event/event.service';
import { eventDeadlineText } from '../home/event-row';
import { EventFrameComponent } from './event-frame.component';
import { EventFrameState } from './event-frame.state';

@Component({ template: '' })
class BlankPageComponent {}

@Component({ imports: [RouterOutlet], template: '<router-outlet />' })
class BlankHostComponent {}

function event(deadline?: Date, canManage = true) {
  return create(EventSchema, {
    id: 'e1',
    canManage,
    effectiveStatus: LifecycleStatus.OPEN,
    pendingPaymentCount: 2,
    settings: create(EventSettingsSchema, {
      title: '12/20 桌遊聚會',
      registrationDeadline: deadline && timestampFromDate(deadline),
    }),
  });
}

async function setup(canManage = true, firstError?: ConnectError) {
  const events = { getEvent: vi.fn().mockResolvedValue({ event: event(undefined, canManage) }) };
  if (firstError) events.getEvent.mockRejectedValueOnce(firstError);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([
        {
          path: 'manage/e/:id',
          component: EventFrameComponent,
          children: [{ path: 'settings', component: BlankPageComponent }],
        },
      ]),
      { provide: EventService, useValue: events },
    ],
  });
  const router = TestBed.inject(Router);
  const fixture = TestBed.createComponent(BlankHostComponent);
  await router.navigateByUrl('/manage/e/e1/settings');
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { el: fixture.nativeElement as HTMLElement, events, fixture };
}

describe('EventFrameComponent', () => {
  it('heads the page with the event, its status and its three tabs', async () => {
    const { el, events } = await setup();
    expect(events.getEvent).toHaveBeenCalledWith('e1');
    expect(el.querySelector('h1')?.textContent).toBe('12/20 桌遊聚會');
    expect(el.querySelector('a[href="/manage"]')?.textContent).toContain('我經營的');
    expect(el.querySelector('nav')?.getAttribute('aria-label')).toBe('活動管理');
    const tabs = Array.from(el.querySelectorAll('nav[aria-label="活動管理"] a'));
    expect(tabs.map((a) => a.getAttribute('href'))).toEqual([
      '/manage/e/e1/registrations',
      '/manage/e/e1/payments',
      '/manage/e/e1/settings',
    ]);
    expect(el.textContent).toContain('沒有報名截止時間');
  });

  it('shows no head for an event the caller cannot manage', async () => {
    const { el } = await setup(false);
    expect(el.querySelector('h1')).toBeNull();
    expect(el.querySelector('nav')).toBeNull();
    expect(el.querySelector('a[href="/manage"]')?.textContent).toContain('我經營的');
  });

  it('keeps the way back and the tabs after a failure, and the name once read again', async () => {
    const { el, events, fixture } = await setup(
      true,
      new ConnectError('internal error', Code.Internal),
    );
    expect(el.querySelector('h1')).toBeNull();
    expect(el.querySelector('a[href="/manage"]')).not.toBeNull();
    expect(el.querySelectorAll('nav[aria-label="活動管理"] a').length).toBe(3);

    const state = fixture.debugElement
      .query(By.directive(EventFrameComponent))
      .injector.get(EventFrameState);
    state.reopen('e1');
    await fixture.whenStable();
    fixture.detectChanges();
    expect(el.querySelector('h1')?.textContent).toBe('12/20 桌遊聚會');
    state.reopen('e1');
    expect(events.getEvent).toHaveBeenCalledTimes(2);
  });

  it('leaves only the link to 我經營的 for an event that is not there', async () => {
    const { el } = await setup(true, new ConnectError('not found', Code.NotFound));
    expect(el.querySelector('a[href="/manage"]')).not.toBeNull();
    expect(el.querySelector('nav')).toBeNull();
    expect(el.querySelector('h1')).toBeNull();
  });

  it('says when registration closes', () => {
    const now = new Date('2026-12-15T00:00:00Z');
    const text = eventDeadlineText(event(new Date('2026-12-18T15:59:00Z')), now);
    expect(text).toMatch(/^還有 3 天 · 12\/18（五）23:59 截止報名$/);
  });
});
