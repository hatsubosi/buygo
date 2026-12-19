import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiAlert } from './alert';

@Component({
  imports: [UiAlert],
  template: `
    <ui-alert id="failed">登入沒有成功</ui-alert>
    <ui-alert id="todo" tone="warn">
      <strong>還有 3 筆付款待確認</strong>
      <button uiAlertAction type="button">去確認</button>
    </ui-alert>
  `,
})
class Host {}

describe('UiAlert', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    return {
      failed: el.querySelector('#failed') as HTMLElement,
      todo: el.querySelector('#todo') as HTMLElement,
    };
  }

  it('is a danger band announced as an alert unless told otherwise', () => {
    const { failed } = setup();
    expect(failed.classList).toContain('tone-danger');
    expect(failed.getAttribute('role')).toBe('alert');
    expect(failed.textContent?.trim()).toBe('登入沒有成功');
  });

  it('takes a tone, is not an alert then, and puts the action after the text', () => {
    const { todo } = setup();
    expect(todo.classList).toContain('tone-warn');
    expect(todo.hasAttribute('role')).toBe(false);
    expect(todo.querySelector('.body strong')?.textContent).toBe('還有 3 筆付款待確認');
    expect(todo.querySelector('.body button')).toBeNull();
    expect(todo.lastElementChild?.textContent).toBe('去確認');
  });
});
