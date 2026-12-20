import { Component } from '@angular/core';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { type SpecTemplate, SpecTemplateSchema } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { SpecTemplateWrite } from '../../../core/groupbuy/groupbuy.service';
import { UiDialog } from '../../../shared/ui/dialog/dialog.service';
import { SpecTemplateDialogComponent, type SpecTemplateDialogData } from './spec-template-dialog';

@Component({ template: '' })
class Host {}

type Run = SpecTemplateDialogData['run'];

const stored = create(SpecTemplateSchema, {
  id: 's1',
  name: '衣服尺寸',
  specNames: ['XL', 'S', 'M'],
});

let fixture: ComponentFixture<Host>;

async function settle() {
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
}

const removeFn = vi.fn();

async function open(template: SpecTemplate | null = null, run?: Run) {
  const runFn = vi.fn<Run>(run ?? (() => Promise.resolve()));
  const ref = TestBed.inject(UiDialog).open<
    SpecTemplateDialogComponent,
    SpecTemplateDialogData,
    boolean
  >(SpecTemplateDialogComponent, {
    size: 'form',
    data: { template, run: runFn, remove: removeFn },
  });
  const closed = vi.fn();
  ref.closed.subscribe(closed);
  await settle();
  return { run: runFn, closed };
}

const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]')!;
const field = (name: string) =>
  dialog().querySelector<HTMLInputElement | HTMLTextAreaElement>(`[data-field="${name}"]`)!;
const button = (text: string) =>
  Array.from(dialog().querySelectorAll('button')).find((b) => b.textContent?.trim() === text)!;
/** The message under a field: the element its aria-describedby points at, while the field is invalid. */
const fieldError = (name: string) => {
  const f = field(name);
  if (f.getAttribute('aria-invalid') !== 'true') return '';
  return (
    document.getElementById(f.getAttribute('aria-describedby') ?? '')?.textContent?.trim() ?? ''
  );
};

function type(name: string, value: string) {
  const input = field(name);
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

async function press(text: string) {
  button(text).click();
  await settle();
  await settle();
}

beforeEach(() => {
  fixture = TestBed.createComponent(Host);
  fixture.autoDetectChanges();
});

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('SpecTemplateDialogComponent: new', () => {
  it('has a name and a textarea for the spec names, with a hint to write one per line', async () => {
    await open();
    expect(dialog().querySelector('h3')?.textContent).toBe('新增規格模板');
    const labels = Array.from(dialog().querySelectorAll('label')).map((l) =>
      l.firstElementChild?.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(labels).toEqual(['名稱', '規格名稱']);
    expect(field('specNames').tagName).toBe('TEXTAREA');
    expect(dialog().textContent).toContain('一行一個');
    expect(button('新增')).toBeDefined();
  });

  it('sends the names trimmed, blank lines dropped and the typed order kept', async () => {
    const { run, closed } = await open();
    type('name', ' 衣服尺寸 ');
    type('specNames', ' XL \n\n  S\r\n　M　 \n');
    await press('新增');
    const [payload, editing] = run.mock.calls[0] as [SpecTemplateWrite, unknown];
    expect(payload).toEqual({ name: '衣服尺寸', specNames: ['XL', 'S', 'M'] });
    expect(editing).toBeNull();
    expect(closed).toHaveBeenCalledWith(true);
  });

  it('refuses a blank form at the fields and focuses the first', async () => {
    const { run } = await open();
    await press('新增');
    expect(run).not.toHaveBeenCalled();
    expect(fieldError('name')).toBe('請填寫名稱');
    expect(fieldError('specNames')).toContain('至少');
    expect(document.activeElement).toBe(field('name'));
  });

  it('counts only the lines with text: blank lines are no spec', async () => {
    const { run } = await open();
    type('name', '尺寸');
    type('specNames', '\n   \n\n');
    await press('新增');
    expect(run).not.toHaveBeenCalled();
    expect(fieldError('specNames')).toContain('至少');
    expect(document.activeElement).toBe(field('specNames'));
  });

  it('allows a spec name of 50 characters and refuses 51, emoji included', async () => {
    const { run } = await open();
    type('name', '尺寸');
    type('specNames', `${'😀'.repeat(51)}\nS`);
    await press('新增');
    expect(run).not.toHaveBeenCalled();
    expect(fieldError('specNames')).toContain('50');
    type('specNames', `${'😀'.repeat(50)}\nS`);
    await press('新增');
    expect(run).toHaveBeenCalledTimes(1);
  });

  it('names the repeated spec name', async () => {
    const { run } = await open();
    type('name', '尺寸');
    type('specNames', 'S\nM\n  S ');
    await press('新增');
    expect(run).not.toHaveBeenCalled();
    expect(fieldError('specNames')).toContain('「S」');
  });

  it('keeps the input and shows the server sentence by the buttons', async () => {
    const { closed } = await open(null, () =>
      Promise.reject(new Error('連不上伺服器，請再試一次')),
    );
    type('name', '尺寸');
    type('specNames', 'S\nM');
    await press('新增');
    expect(dialog().querySelector('[role="alert"]')?.textContent).toContain('連不上伺服器');
    expect(field('name').value).toBe('尺寸');
    expect(field('specNames').value).toBe('S\nM');
    expect(closed).not.toHaveBeenCalled();
  });
});

describe('SpecTemplateDialogComponent: edit', () => {
  it('is prefilled, one spec name per line in order', async () => {
    await open(stored);
    expect(dialog().querySelector('h3')?.textContent).toBe('編輯規格模板');
    expect(field('name').value).toBe('衣服尺寸');
    expect(field('specNames').value).toBe('XL\nS\nM');
    expect(button('儲存')).toBeDefined();
  });

  it('sends the changed names with the template it edits', async () => {
    const { run } = await open(stored);
    type('specNames', 'XL\nS\nM\nL');
    await press('儲存');
    const [payload, editing] = run.mock.calls[0] as [SpecTemplateWrite, SpecTemplate];
    expect(payload).toEqual({ name: '衣服尺寸', specNames: ['XL', 'S', 'M', 'L'] });
    expect(editing.id).toBe('s1');
  });
});

describe('SpecTemplateDialogComponent: 刪除', () => {
  it('is not on the form that adds a template', async () => {
    await open();
    expect(button('刪除')).toBeUndefined();
  });

  it('is on the form that edits one: it closes the dialog and hands the template to the page', async () => {
    const { run, closed } = await open(stored);
    await press('刪除');
    expect(removeFn).toHaveBeenCalledWith(stored);
    expect(run).not.toHaveBeenCalled();
    expect(closed).toHaveBeenCalledWith(undefined);
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });
});
