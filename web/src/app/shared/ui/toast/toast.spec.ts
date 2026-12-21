import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { UiToastHost } from './toast-host';
import { UiToastService } from './toast.service';

describe('UiToast', () => {
  let fixture: ComponentFixture<UiToastHost>;
  let toasts: UiToastService;
  let el: HTMLElement;

  const render = () => fixture.detectChanges();
  const toastEl = () => el.querySelector<HTMLElement>('.ui-toast');

  beforeEach(() => {
    vi.useFakeTimers();
    fixture = TestBed.createComponent(UiToastHost);
    toasts = TestBed.inject(UiToastService);
    el = fixture.nativeElement;
    render();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('shows a normal toast in the status region and removes it after 4 s', () => {
    toasts.show('已儲存');
    render();
    expect(el.querySelector('[role="status"] .ui-toast')?.textContent).toContain('已儲存');
    expect(el.querySelector('[role="status"] .ui-toast__check')).not.toBeNull();
    expect(el.querySelector('.ui-toast__close')).toBeNull();

    vi.advanceTimersByTime(3999);
    render();
    expect(toastEl()).not.toBeNull();

    vi.advanceTimersByTime(1);
    render();
    expect(toastEl()).toBeNull();
  });

  it('keeps an error toast for 8 s, in the alert region, with a close button', () => {
    toasts.error('連不上伺服器');
    render();
    expect(el.querySelector('[role="alert"] .ui-toast--error')?.textContent).toContain(
      '連不上伺服器',
    );
    const close = el.querySelector<HTMLButtonElement>('.ui-toast__close');
    expect(close?.getAttribute('aria-label')).toBe('關閉');

    vi.advanceTimersByTime(7999);
    render();
    expect(toastEl()).not.toBeNull();

    vi.advanceTimersByTime(1);
    render();
    expect(toastEl()).toBeNull();
  });

  it('closes an error toast with its close button', () => {
    toasts.error('連不上伺服器');
    render();
    el.querySelector<HTMLButtonElement>('.ui-toast__close')!.click();
    render();
    expect(toastEl()).toBeNull();
  });

  it('shows one toast at a time: a new one replaces the old and restarts the clock', () => {
    toasts.show('已儲存');
    render();
    vi.advanceTimersByTime(3000);
    toasts.error('連不上伺服器');
    render();

    expect(el.querySelectorAll('.ui-toast').length).toBe(1);
    expect(toastEl()?.textContent).toContain('連不上伺服器');
    expect(el.querySelector('[role="status"] .ui-toast')).toBeNull();

    // The old toast's timer (4 s from its start) must not cut the new one short.
    vi.advanceTimersByTime(7999);
    render();
    expect(toastEl()?.textContent).toContain('連不上伺服器');
    vi.advanceTimersByTime(1);
    render();
    expect(toastEl()).toBeNull();
  });

  it('pauses while hovered and resumes with the time that was left', () => {
    toasts.show('已儲存');
    render();
    vi.advanceTimersByTime(1000);
    toastEl()!.dispatchEvent(new MouseEvent('mouseenter'));
    vi.advanceTimersByTime(10_000);
    render();
    expect(toastEl()).not.toBeNull();

    toastEl()!.dispatchEvent(new MouseEvent('mouseleave'));
    vi.advanceTimersByTime(2999);
    render();
    expect(toastEl()).not.toBeNull();
    vi.advanceTimersByTime(1);
    render();
    expect(toastEl()).toBeNull();
  });

  describe('with motion (the fast time is 120ms)', () => {
    beforeEach(() => document.documentElement.style.setProperty('--t-fast', '120ms'));
    afterEach(() => document.documentElement.style.removeProperty('--t-fast'));

    it('leaves when its time is up, and is gone once it has left', () => {
      toasts.show('已儲存');
      render();
      vi.advanceTimersByTime(4000);
      render();
      expect(toastEl()?.classList).toContain('ui-toast--leaving');
      vi.advanceTimersByTime(119);
      render();
      expect(toastEl()).not.toBeNull();
      vi.advanceTimersByTime(1);
      render();
      expect(toastEl()).toBeNull();
    });

    it('shows a new toast at once while the old one is leaving', () => {
      toasts.error('連不上伺服器');
      render();
      el.querySelector<HTMLButtonElement>('.ui-toast__close')?.click();
      render();
      expect(toastEl()?.classList).toContain('ui-toast--leaving');
      toasts.show('已儲存');
      render();
      expect(toastEl()?.textContent).toContain('已儲存');
      expect(toastEl()?.classList).not.toContain('ui-toast--leaving');
      // The old toast's leaving must not take the new one with it.
      vi.advanceTimersByTime(3999);
      render();
      expect(toastEl()?.textContent).toContain('已儲存');
    });
  });

  it('pauses while keyboard focus is inside', () => {
    toasts.error('連不上伺服器');
    render();
    toastEl()!.dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
    vi.advanceTimersByTime(20_000);
    render();
    expect(toastEl()).not.toBeNull();
    toastEl()!.dispatchEvent(new FocusEvent('focusout', { bubbles: true }));
    vi.advanceTimersByTime(8000);
    render();
    expect(toastEl()).toBeNull();
  });
});
