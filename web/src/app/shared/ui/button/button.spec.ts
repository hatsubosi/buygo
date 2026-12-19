import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiButton } from './button';

@Component({
  imports: [UiButton],
  template: `
    <button
      uiButton="primary"
      [submitting]="saving()"
      [disabled]="off()"
      (click)="clicks = clicks + 1"
    >
      儲存
    </button>
    <a uiButton="secondary" href="/x" [disabled]="off()">回首頁</a>
    <button id="remove" uiButton="text-danger" size="small">移除</button>
    <button id="wide" uiButton="secondary" wide>從常用管理員加入</button>
  `,
})
class Host {
  readonly saving = signal(false);
  readonly off = signal(false);
  clicks = 0;
}

describe('UiButton', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const button = fixture.nativeElement.querySelector('button') as HTMLButtonElement;
    const link = fixture.nativeElement.querySelector('a') as HTMLAnchorElement;
    return { fixture, host: fixture.componentInstance, button, link };
  }

  it('renders the variant class and type="button" by default', () => {
    const { button } = setup();
    expect(button.classList).toContain('ui-btn');
    expect(button.classList).toContain('ui-btn--primary');
    expect(button.type).toBe('button');
    expect(button.disabled).toBe(false);
  });

  it('draws text-danger as a text button, and marks the small and the wide ones', () => {
    const { fixture } = setup();
    const remove = fixture.nativeElement.querySelector('#remove') as HTMLButtonElement;
    const wide = fixture.nativeElement.querySelector('#wide') as HTMLButtonElement;
    expect(remove.classList).toContain('ui-btn--text');
    expect(remove.classList).toContain('ui-btn--text-danger');
    expect(remove.classList).toContain('ui-btn--small');
    expect(remove.classList).not.toContain('ui-btn--wide');
    expect(wide.classList).toContain('ui-btn--wide');
    expect(wide.classList).not.toContain('ui-btn--small');
  });

  it('is disabled while submitting, keeps its label and shows a spinner', () => {
    const { fixture, host, button } = setup();
    host.saving.set(true);
    fixture.detectChanges();

    expect(button.disabled).toBe(true);
    expect(button.getAttribute('aria-busy')).toBe('true');
    expect(button.textContent).toContain('儲存');
    expect(button.querySelector('.ui-btn__spinner')).not.toBeNull();

    button.click();
    expect(host.clicks).toBe(0);
  });

  it('comes back when submitting ends (no fixed timeout)', () => {
    const { fixture, host, button } = setup();
    host.saving.set(true);
    fixture.detectChanges();
    host.saving.set(false);
    fixture.detectChanges();

    expect(button.disabled).toBe(false);
    expect(button.querySelector('.ui-btn__spinner')).toBeNull();
    button.click();
    expect(host.clicks).toBe(1);
  });

  it('marks a disabled link aria-disabled and takes it out of the tab order', () => {
    const { fixture, host, link } = setup();
    host.off.set(true);
    fixture.detectChanges();
    expect(link.getAttribute('aria-disabled')).toBe('true');
    expect(link.getAttribute('tabindex')).toBe('-1');
    expect(link.hasAttribute('disabled')).toBe(false);
  });
});
