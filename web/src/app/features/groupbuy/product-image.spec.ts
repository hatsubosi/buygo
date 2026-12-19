import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { coverColour } from '../../shared/utils/cover-colour';
import { ProductImageComponent } from './product-image';

@Component({
  imports: [ProductImageComponent],
  template: `<app-product-image [itemId]="itemId()" [url]="url()" [gradient]="gradient()" />`,
})
class HostComponent {
  readonly itemId = signal('0b9f2c1e-7a54-4d0e-9a3b-1c2d3e4f5a6b');
  readonly url = signal('');
  readonly gradient = signal(false);
}

function setup() {
  const fixture = TestBed.createComponent(HostComponent);
  fixture.detectChanges();
  const host = fixture.nativeElement.querySelector('app-product-image') as HTMLElement;
  return { fixture, host, cmp: fixture.componentInstance };
}

describe('ProductImageComponent', () => {
  it('shows the picture when it has a URL', () => {
    const { fixture, host, cmp } = setup();
    cmp.url.set('https://img/a.jpg');
    fixture.detectChanges();
    expect(host.querySelector('img')?.getAttribute('src')).toBe('https://img/a.jpg');
  });

  it('draws the flat colour of the ID where there is no picture', () => {
    const { host, cmp } = setup();
    expect(host.querySelector('img')).toBeNull();
    expect(host.style.background).toBe(coverColour(cmp.itemId()));
    expect(host.style.background).toMatch(/^var\(--cover-solid-[1-6]\)$/);
  });

  it('gives the same ID the same colour on every instance', () => {
    const a = setup();
    const b = setup();
    expect(a.host.style.background).toBe(b.host.style.background);
  });

  it('draws the neutral colour when the item has no ID yet', () => {
    const { fixture, host, cmp } = setup();
    cmp.itemId.set('');
    fixture.detectChanges();
    expect(host.style.background).toBe('var(--surface-sunken)');
  });

  it('draws the gradient where the caller asks for it', () => {
    const { fixture, host, cmp } = setup();
    cmp.gradient.set(true);
    fixture.detectChanges();
    expect(host.style.background).toBe('var(--cover-gradient)');
  });

  it('falls back to the placeholder when the picture fails to load', () => {
    const { fixture, host, cmp } = setup();
    cmp.url.set('https://img/broken.jpg');
    fixture.detectChanges();
    host.querySelector('img')?.dispatchEvent(new Event('error'));
    fixture.detectChanges();
    expect(host.querySelector('img')).toBeNull();
    expect(host.style.background).toBe(coverColour(cmp.itemId()));
  });
});
