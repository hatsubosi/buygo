import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiBottomBar } from './bottom-bar';

@Component({
  imports: [UiBottomBar],
  template: `@if (shown()) {
    <footer uiBottomBar [style.position]="position()">bar</footer>
  }`,
})
class HostComponent {
  readonly shown = signal(true);
  readonly position = signal('fixed');
}

describe('UiBottomBar', () => {
  let height = 72;
  let callback: (() => void) | undefined;
  let disconnected = false;

  beforeEach(() => {
    height = 72;
    callback = undefined;
    disconnected = false;
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(() => height);
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(cb: () => void) {
          callback = cb;
        }
        observe = vi.fn();
        disconnect() {
          disconnected = true;
        }
      },
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    document.body.classList.remove('has-bottom-bar');
    document.documentElement.style.removeProperty('--bottom-bar-height');
  });

  it('sets the body class and the measured height, and follows size changes', () => {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    expect(document.body.classList).toContain('has-bottom-bar');
    expect(document.documentElement.style.getPropertyValue('--bottom-bar-height')).toBe('72px');

    height = 110;
    callback?.();
    expect(document.documentElement.style.getPropertyValue('--bottom-bar-height')).toBe('110px');

    height = 0; // hidden by CSS
    callback?.();
    expect(document.body.classList).not.toContain('has-bottom-bar');
    expect(document.documentElement.style.getPropertyValue('--bottom-bar-height')).toBe('');
  });

  it('removes both when the bar goes away', () => {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    expect(document.body.classList).toContain('has-bottom-bar');

    fixture.componentInstance.shown.set(false);
    fixture.detectChanges();
    expect(document.body.classList).not.toContain('has-bottom-bar');
    expect(document.documentElement.style.getPropertyValue('--bottom-bar-height')).toBe('');
    expect(disconnected).toBe(true);
  });

  it('counts a bar that is not fixed on this width as no bar', () => {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.componentInstance.position.set('static');
    fixture.detectChanges();
    expect(document.body.classList).not.toContain('has-bottom-bar');
  });

  it('removes both when the page is destroyed', () => {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    fixture.destroy();
    expect(document.body.classList).not.toContain('has-bottom-bar');
    expect(document.documentElement.style.getPropertyValue('--bottom-bar-height')).toBe('');
  });
});
