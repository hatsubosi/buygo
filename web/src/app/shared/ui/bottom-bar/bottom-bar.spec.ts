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

@Component({
  imports: [UiBottomBar],
  template: `<footer uiBottomBar="row">NT$1,200</footer>
    <footer uiBottomBar="column">儲存</footer>`,
})
class LayoutHostComponent {}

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

  it('leaves the look to the page unless a layout is named', () => {
    const bare = TestBed.createComponent(HostComponent);
    bare.detectChanges();
    expect(bare.nativeElement.querySelector('footer').className).toBe('');
    bare.destroy();

    const fixture = TestBed.createComponent(LayoutHostComponent);
    fixture.detectChanges();
    const [row, column] = fixture.nativeElement.querySelectorAll('footer') as HTMLElement[];
    expect(row.className).toBe('ui-bottom-bar');
    expect(column.className).toBe('ui-bottom-bar ui-bottom-bar--column');
  });

  it('removes both when the page is destroyed', () => {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    fixture.destroy();
    expect(document.body.classList).not.toContain('has-bottom-bar');
    expect(document.documentElement.style.getPropertyValue('--bottom-bar-height')).toBe('');
  });
});
