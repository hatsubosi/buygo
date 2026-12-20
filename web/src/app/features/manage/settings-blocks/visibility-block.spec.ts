import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { ItemVisibility } from '../../../core/api/gen/buygo/v1/common_pb';
import { itemVisibility, storedItemVisibility, VisibilityBlockComponent } from './visibility-block';

function setup(value?: ItemVisibility) {
  const control = itemVisibility();
  if (value !== undefined) control.setValue(value);
  const fixture = TestBed.createComponent(VisibilityBlockComponent);
  fixture.componentRef.setInput('control', control);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const radios = () => Array.from(el.querySelectorAll<HTMLInputElement>('input[type="radio"]'));
  return { fixture, el, control, radios };
}

describe('VisibilityBlockComponent (GB-25, EV-07)', () => {
  it('offers the two options in the owner words, as a group named 誰看得到', () => {
    const t = setup();
    expect(t.el.querySelector('[role="radiogroup"]')?.getAttribute('aria-label')).toBe('誰看得到');
    expect(t.radios().map((r) => r.closest('label')?.textContent?.trim())).toEqual([
      '所有人（會出現在首頁）',
      '登入的人（要有連結，不在首頁）',
    ]);
  });

  it('starts with 所有人 chosen', () => {
    const t = setup();
    expect(t.radios().map((r) => r.checked)).toEqual([true, false]);
    expect(t.control.value).toBe(ItemVisibility.EVERYONE);
  });

  it('shows a stored 登入的人', () => {
    const t = setup(ItemVisibility.SIGNED_IN);
    expect(t.radios().map((r) => r.checked)).toEqual([false, true]);
  });

  it('puts the choice into the control and marks it changed', () => {
    const t = setup();
    expect(t.control.dirty).toBe(false);
    t.radios()[1].click();
    expect(t.control.value).toBe(ItemVisibility.SIGNED_IN);
    expect(t.control.dirty).toBe(true);
    t.radios()[0].click();
    expect(t.control.value).toBe(ItemVisibility.EVERYONE);
  });

  it('reads an unset or unknown stored value as 所有人', () => {
    expect(storedItemVisibility(undefined)).toBe(ItemVisibility.EVERYONE);
    expect(storedItemVisibility(ItemVisibility.UNSPECIFIED)).toBe(ItemVisibility.EVERYONE);
    expect(storedItemVisibility(ItemVisibility.SIGNED_IN)).toBe(ItemVisibility.SIGNED_IN);
  });
});
