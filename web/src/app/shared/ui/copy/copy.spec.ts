import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { UiToastService } from '../toast/toast.service';
import { UiCopy } from './copy';

@Component({
  imports: [UiCopy],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<button type="button" [uiCopy]="text()">複製</button>`,
})
class Host {
  readonly text = signal('usr_2f9c41');
}

function setup(writeText: (text: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
  const toast = { show: vi.fn(), error: vi.fn() };
  TestBed.configureTestingModule({ providers: [{ provide: UiToastService, useValue: toast }] });
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const button = (fixture.nativeElement as HTMLElement).querySelector('button') as HTMLElement;
  return { fixture, button, toast };
}

/** Lets the click's promise chain finish. */
const settle = () => new Promise<void>((resolve) => setTimeout(resolve));

describe('UiCopy', () => {
  afterEach(() => {
    Reflect.deleteProperty(navigator, 'clipboard');
  });

  it('copies the text it has now and says so', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const { fixture, button, toast } = setup(writeText);
    button.click();
    await settle();
    expect(writeText).toHaveBeenCalledWith('usr_2f9c41');
    expect(toast.show).toHaveBeenCalledWith('已複製');
    fixture.componentInstance.text.set('usr_other');
    fixture.detectChanges();
    button.click();
    await settle();
    expect(writeText).toHaveBeenLastCalledWith('usr_other');
  });

  it('says to select the text by hand when the browser refuses', async () => {
    const { button, toast } = setup(vi.fn().mockRejectedValue(new Error('denied')));
    button.click();
    await settle();
    expect(toast.show).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledWith('無法複製，請手動選取');
  });
});
