import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import {
  ContactPlatform,
  OrganizerContactVisibility,
  OrganizerContactsSchema,
} from '../../../core/api/gen/buygo/v1/common_pb';
import { MeSchema } from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { OrganizerContactsBlockComponent } from './organizer-contacts-block';
import { contactsArray, contactsVisibility, fillContacts } from './organizer-contacts-form';

function setup(displayName = '小安', participantsLabel = '已下單的人') {
  TestBed.configureTestingModule({
    providers: [
      {
        provide: AuthService,
        useValue: { user: signal(create(MeSchema, { id: 'u1', displayName })) },
      },
    ],
  });
  const rows = contactsArray();
  const visibility = contactsVisibility();
  const fixture = TestBed.createComponent(OrganizerContactsBlockComponent);
  fixture.componentRef.setInput('rows', rows);
  fixture.componentRef.setInput('visibility', visibility);
  fixture.componentRef.setInput('participantsLabel', participantsLabel);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const rowEls = () => Array.from(el.querySelectorAll<HTMLElement>('[data-testid="contact-row"]'));
  const addButton = () =>
    Array.from(el.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === '新增聯絡方式',
    ) as HTMLButtonElement;
  const add = () => {
    addButton().click();
    fixture.detectChanges();
  };
  return { fixture, el, rows, visibility, rowEls, addButton, add };
}

describe('OrganizerContactsBlockComponent', () => {
  it('starts named for a screen reader, with no rows and no audience to choose yet', () => {
    const t = setup();
    // The page names the part (the row that folds); the block names its group.
    expect(t.el.getAttribute('role')).toBe('group');
    expect(t.el.getAttribute('aria-label')).toBe('主辦人聯絡方式');
    expect(t.rowEls().length).toBe(0);
    expect(t.el.textContent).toContain('最多 5 個');
    expect(t.el.querySelector('input[type="radio"]')).toBeNull();
  });

  it('adds a row that starts with the signed-in name, and marks the form changed', () => {
    const t = setup('小安');
    expect(t.rows.dirty).toBe(false);
    t.add();
    expect(t.rowEls().length).toBe(1);
    expect(t.rows.at(0).getRawValue()).toEqual({
      label: '小安',
      platform: ContactPlatform.UNSPECIFIED,
      handle: '',
    });
    expect(t.rows.dirty).toBe(true);
    const fields = Array.from(t.rowEls()[0].querySelectorAll('label')).map((l) =>
      l.querySelector('.ui-field__name')?.textContent?.trim(),
    );
    expect(fields).toEqual(['稱呼', '平台', '帳號']);
    expect(t.rowEls()[0].querySelector('legend')?.textContent).toBe('聯絡方式 1');
  });

  it('cuts a long display name to the label limit', () => {
    const t = setup('名'.repeat(80));
    t.add();
    expect(t.rows.at(0).controls.label.value.length).toBe(50);
  });

  it('stops at five and says so', () => {
    const t = setup();
    for (let i = 0; i < 5; i++) t.add();
    expect(t.rowEls().length).toBe(5);
    expect(t.addButton().disabled).toBe(true);
    expect(t.el.textContent).toContain('最多 5 個');
    t.addButton().click();
    expect(t.rows.length).toBe(5);
  });

  it('removes a row and frees the add button again', () => {
    const t = setup();
    for (let i = 0; i < 5; i++) t.add();
    const remove = t.rowEls()[1].querySelector('button') as HTMLButtonElement;
    expect(remove.getAttribute('aria-label')).toBe('移除聯絡方式 2');
    remove.click();
    t.fixture.detectChanges();
    expect(t.rows.length).toBe(4);
    expect(t.addButton().disabled).toBe(false);
  });

  it('offers the audience once there is a row, in the words of its page', () => {
    const t = setup('小安', '已報名的人');
    t.add();
    const labels = Array.from(
      t.el.querySelectorAll('[role="radiogroup"][aria-label="聯絡方式誰看得到"] ui-choice'),
    ).map((c) => c.textContent?.replace(/\s+/g, ' ').trim());
    expect(labels).toEqual(['已報名的人', '所有人 （看得到這一頁的人都看得到）']);
    const radios = Array.from(
      t.el.querySelectorAll<HTMLInputElement>(
        '[role="radiogroup"][aria-label="聯絡方式誰看得到"] input',
      ),
    );
    expect(radios.map((r) => r.checked)).toEqual([true, false]);
    radios[1].click();
    expect(t.visibility.value).toBe(OrganizerContactVisibility.EVERYONE);
  });

  it('shows what is stored, including a stored audience of everyone', () => {
    const t = setup();
    fillContacts(
      t.rows,
      create(OrganizerContactsSchema, {
        visibility: OrganizerContactVisibility.EVERYONE,
        contacts: [{ label: '客服', platform: ContactPlatform.DISCORD, handle: 'help#1' }],
      }),
    );
    t.visibility.setValue(OrganizerContactVisibility.EVERYONE);
    t.fixture.detectChanges();
    const row = t.rowEls()[0];
    const [label, handle] = Array.from(row.querySelectorAll('input'));
    expect(label.value).toBe('客服');
    expect(handle.value).toBe('help#1');
    expect(row.querySelector('select')?.selectedOptions[0].textContent?.trim()).toBe('Discord');
    expect(
      t.el.querySelectorAll<HTMLInputElement>(
        '[role="radiogroup"][aria-label="聯絡方式誰看得到"] input',
      )[1].checked,
    ).toBe(true);
  });

  it('lists the platforms by the same names as the order form', () => {
    const t = setup();
    t.add();
    const options = Array.from(t.rowEls()[0].querySelectorAll('option')).map((o) =>
      o.textContent?.trim(),
    );
    expect(options).toEqual(['請選擇', 'LINE', 'Discord', 'Plurk', '其他']);
  });

  it('shows an error under the field and links it to the input once touched', () => {
    const t = setup('');
    t.add();
    expect(t.el.querySelector('.ui-field__error')).toBeNull();
    t.rows.markAllAsTouched();
    t.fixture.detectChanges();
    const errors = Array.from(t.el.querySelectorAll('.ui-field__error')).map((e) => e.textContent);
    expect(errors).toEqual(['請填寫稱呼', '請選擇平台', '請填寫帳號']);
    for (const input of Array.from(t.rowEls()[0].querySelectorAll('input, select'))) {
      expect(input.getAttribute('aria-invalid')).toBe('true');
      const id = input.getAttribute('aria-describedby') ?? '';
      expect(t.el.querySelector(`#${id}`)).not.toBeNull();
    }
  });

  it('limits what can be typed to the backend limits', () => {
    const t = setup();
    t.add();
    const [label, handle] = Array.from(t.rowEls()[0].querySelectorAll('input'));
    expect(label.maxLength).toBe(50);
    expect(handle.maxLength).toBe(100);
  });

  it('moves focus on after adding and removing', async () => {
    const t = setup();
    document.body.appendChild(t.el);
    t.add();
    await t.fixture.whenStable();
    expect(t.rowEls()[0].querySelector('select')).toBe(document.activeElement);
    t.add();
    await t.fixture.whenStable();
    expect(t.rowEls()[1].querySelector('select')).toBe(document.activeElement);
    (t.rowEls()[0].querySelector('button') as HTMLButtonElement).click();
    t.fixture.detectChanges();
    await t.fixture.whenStable();
    expect(document.activeElement).toBe(t.addButton());
    t.el.remove();
  });
});
