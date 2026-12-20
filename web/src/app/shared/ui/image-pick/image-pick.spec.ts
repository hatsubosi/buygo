import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { coverColour } from '../../utils/cover-colour';
import { UiImagePick } from './image-pick';

@Component({
  imports: [UiImagePick],
  template: `
    <ui-image-pick
      what="商品圖"
      [itemId]="id()"
      [url]="url()"
      [busy]="busy()"
      [add]="add()"
      [of]="of()"
      (picked)="picked.push($event)"
      (removed)="removed = removed + 1"
    />
  `,
})
class Host {
  readonly id = signal<string | undefined>('p1');
  readonly url = signal('');
  readonly busy = signal(false);
  readonly add = signal(false);
  readonly of = signal('');
  readonly picked: File[] = [];
  removed = 0;
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const buttons = () => Array.from(el.querySelectorAll('button'));
  const choose = (name: string) => {
    const field = el.querySelector('input[type="file"]') as HTMLInputElement;
    Object.defineProperty(field, 'files', { value: [new File(['x'], name)], configurable: true });
    field.dispatchEvent(new Event('change'));
  };
  return { fixture, host: fixture.componentInstance, el, buttons, choose };
}

describe('UiImagePick', () => {
  it('without a picture shows the colour of the item with the word on it, and one button', () => {
    const { fixture, host, el, buttons } = setup();
    const thumb = el.querySelector('.thumb') as HTMLElement;
    expect(text(thumb)).toBe('商品圖');
    expect(thumb.getAttribute('aria-hidden')).toBe('true');
    expect(thumb.style.background).toBe(coverColour('p1'));
    expect(buttons().map(text)).toEqual(['上傳商品圖']);
    // Before the item is saved there is no colour of its own yet.
    host.id.set(undefined);
    fixture.detectChanges();
    expect(thumb.style.background).toBe('var(--surface-sunken)');
    expect(thumb.classList).toContain('plain');
  });

  it('hands over the chosen file and can take the same one again', () => {
    const { host, el, choose } = setup();
    const field = el.querySelector('input[type="file"]') as HTMLInputElement;
    expect(field.accept).toBe('image/*');
    expect(field.tabIndex).toBe(-1);
    choose('a.jpg');
    expect(host.picked.map((f) => f.name)).toEqual(['a.jpg']);
    expect(field.value).toBe('');
  });

  it('with a picture shows it without sending a referrer, and offers to change or remove it', () => {
    const { fixture, host, el, buttons } = setup();
    host.url.set('https://img/a.jpg');
    fixture.detectChanges();
    const img = el.querySelector('img') as HTMLImageElement;
    expect(img.src).toBe('https://img/a.jpg');
    expect(img.getAttribute('referrerpolicy')).toBe('no-referrer');
    expect(img.alt).toBe('');
    expect(buttons().map(text)).toEqual(['更換商品圖', '移除商品圖']);
    buttons()[1].click();
    expect(host.removed).toBe(1);
  });

  it('while the upload runs the button waits and there is nothing to remove', () => {
    const { fixture, host, buttons } = setup();
    host.url.set('https://img/a.jpg');
    host.busy.set(true);
    fixture.detectChanges();
    expect(buttons()).toHaveLength(1);
    expect(buttons()[0].disabled).toBe(true);
  });

  it('as an optional picture is only an add button until there is one', () => {
    const { fixture, host, el, buttons } = setup();
    host.add.set(true);
    host.of.set('黑 M');
    fixture.detectChanges();
    expect(el.querySelector('.thumb')).toBeNull();
    expect(buttons()).toHaveLength(1);
    expect(buttons()[0].hasAttribute('uiadd')).toBe(true);
    expect(buttons()[0].getAttribute('aria-label')).toBe('上傳商品圖：黑 M');
    host.url.set('https://img/a.jpg');
    fixture.detectChanges();
    expect(el.querySelector('img')).not.toBeNull();
    expect(buttons().map((b) => b.getAttribute('aria-label') ?? text(b))).toEqual([
      '更換商品圖：黑 M',
      '移除商品圖：黑 M',
    ]);
  });
});
