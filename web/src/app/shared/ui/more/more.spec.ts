import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiMore } from './more';

@Component({
  imports: [UiMore],
  template: `
    <ui-more
      [count]="count()"
      [more]="more()"
      [loading]="loading()"
      [disabled]="disabled()"
      [error]="error()"
      (loadMore)="loads.set(loads() + 1)"
    />
  `,
})
class Host {
  readonly count = signal('顯示 2 人，共 5 人。');
  readonly more = signal(true);
  readonly loading = signal(false);
  readonly disabled = signal(false);
  readonly error = signal('');
  readonly loads = signal(0);
}

describe('UiMore', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = (fixture.nativeElement as HTMLElement).querySelector('ui-more') as HTMLElement;
    const button = () => el.querySelector<HTMLButtonElement>('button');
    return { fixture, host: fixture.componentInstance, el, button };
  }

  it('says how many are shown, and asks for the next ones when pressed', () => {
    const { fixture, host, el, button } = setup();
    expect(el.querySelector('.count')?.textContent).toBe('顯示 2 人，共 5 人。');
    expect(button()?.textContent?.trim()).toBe('載入更多');
    expect(button()?.type).toBe('button');
    expect(button()?.classList).toContain('ui-btn--secondary');
    button()?.click();
    fixture.detectChanges();
    expect(host.loads()).toBe(1);
  });

  it('has no button once everything is shown, and keeps the count', () => {
    const { fixture, host, el, button } = setup();
    host.more.set(false);
    host.count.set('顯示 5 人，共 5 人。');
    fixture.detectChanges();
    expect(button()).toBeNull();
    expect(el.querySelector('.count')?.textContent).toBe('顯示 5 人，共 5 人。');
  });

  it('writes no count line when the list has none', () => {
    const { fixture, host, el, button } = setup();
    host.count.set('');
    fixture.detectChanges();
    expect(el.querySelector('.count')).toBeNull();
    expect(button()).not.toBeNull();
  });

  it('cannot be pressed while the next ones are read or the list is read again', () => {
    const { fixture, host, button } = setup();
    host.loading.set(true);
    fixture.detectChanges();
    expect(button()?.disabled).toBe(true);
    expect(button()?.getAttribute('aria-busy')).toBe('true');
    button()?.click();
    expect(host.loads()).toBe(0);

    host.loading.set(false);
    host.disabled.set(true);
    fixture.detectChanges();
    expect(button()?.disabled).toBe(true);
    expect(button()?.getAttribute('aria-busy')).toBeNull();
  });

  it('says why the next ones did not come, as an alert under the button', () => {
    const { fixture, host, el, button } = setup();
    expect(el.querySelector('[role=alert]')).toBeNull();
    host.error.set('讀取失敗，請再試一次');
    fixture.detectChanges();
    const alert = el.querySelector('[role=alert]');
    expect(alert?.textContent).toBe('讀取失敗，請再試一次');
    expect(
      (button() as Node).compareDocumentPosition(alert as Node) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });
});
