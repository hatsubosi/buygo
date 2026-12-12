import { create } from '@bufbuild/protobuf';
import { timestampDate, timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { AnnouncementSchema } from '../../../core/api/gen/buygo/v1/user_pb';
import {
  announcementErrors,
  announcementPayload,
  announcementPeriod,
  announcementStatus,
  blankValue,
  codePoints,
  valueOf,
  type AnnouncementValue,
} from './announcement-view';

const at = (iso: string) => new Date(iso);
const ann = (startsAt: string, endsAt?: string) =>
  create(AnnouncementSchema, {
    id: 'a1',
    title: '標題',
    startsAt: timestampFromDate(at(startsAt)),
    endsAt: endsAt ? timestampFromDate(at(endsAt)) : undefined,
  });

const value = (extra: Partial<AnnouncementValue> = {}): AnnouncementValue => ({
  title: '標題',
  body: '',
  startsAt: '2026-12-12T10:00',
  endsAt: '',
  pinned: false,
  ...extra,
});

describe('announcementStatus', () => {
  const start = '2026-12-12T02:00:00Z';
  const end = '2026-12-13T02:00:00Z';

  it('is 還沒開始 until the start, and 顯示中 from exactly the start', () => {
    expect(announcementStatus(ann(start, end), at('2026-12-12T01:59:59.999Z'))).toBe('還沒開始');
    expect(announcementStatus(ann(start, end), at(start))).toBe('顯示中');
  });

  it('is 顯示中 until the end, and 已結束 from exactly the end', () => {
    expect(announcementStatus(ann(start, end), at('2026-12-13T01:59:59.999Z'))).toBe('顯示中');
    expect(announcementStatus(ann(start, end), at(end))).toBe('已結束');
  });

  it('never ends without an end', () => {
    expect(announcementStatus(ann(start), at('2099-01-01T00:00:00Z'))).toBe('顯示中');
  });

  it('treats a missing start like the epoch', () => {
    const a = create(AnnouncementSchema, { id: 'x' });
    expect(announcementStatus(a, at(start))).toBe('顯示中');
  });
});

describe('announcementPeriod', () => {
  const now = at('2026-12-12T02:00:00Z');

  it('says 起 and 到 in Taipei time', () => {
    // 2026-11-13T16:30Z is 11/14 00:30 in Taipei.
    expect(announcementPeriod(ann('2026-11-13T16:30:00Z', '2026-12-15T03:00:00Z'), now)).toBe(
      '11/14 起 · 到 12/15',
    );
  });

  it('says there is no end', () => {
    expect(announcementPeriod(ann('2026-11-10T04:00:00Z'), now)).toBe('11/10 起 · 沒有結束時間');
  });

  it('adds the year when it is not this year', () => {
    expect(announcementPeriod(ann('2026-12-01T04:00:00Z', '2027-02-05T04:00:00Z'), now)).toBe(
      '12/01 起 · 到 2027/02/05',
    );
  });
});

describe('codePoints', () => {
  it('counts an emoji as one and a Chinese character as one', () => {
    expect(codePoints('公告')).toBe(2);
    expect(codePoints('😀')).toBe(1);
    expect(codePoints('a😀公')).toBe(3);
  });
});

describe('announcementErrors', () => {
  it('accepts a title of 100 characters and rejects 101', () => {
    expect(announcementErrors(value({ title: '字'.repeat(100) })).title).toBeUndefined();
    expect(announcementErrors(value({ title: '字'.repeat(101) })).title).toBe('標題最多 100 字');
  });

  it('counts emoji in the title as one character each', () => {
    expect(announcementErrors(value({ title: '😀'.repeat(100) })).title).toBeUndefined();
    expect(announcementErrors(value({ title: '😀'.repeat(101) })).title).toBeDefined();
  });

  it('needs a title that is not only whitespace, and counts it trimmed', () => {
    expect(announcementErrors(value({ title: '   　 ' })).title).toBe('請填寫標題');
    expect(announcementErrors(value({ title: '' })).title).toBe('請填寫標題');
    expect(announcementErrors(value({ title: `  ${'字'.repeat(100)}  ` })).title).toBeUndefined();
  });

  it('accepts a body of 5,000 characters and rejects 5,001; a body may be empty', () => {
    expect(announcementErrors(value({ body: '字'.repeat(5000) })).body).toBeUndefined();
    expect(announcementErrors(value({ body: '字'.repeat(5001) })).body).toBe('內文最多 5,000 字');
    expect(announcementErrors(value({ body: '😀'.repeat(5000) })).body).toBeUndefined();
    expect(announcementErrors(value({ body: '' })).body).toBeUndefined();
  });

  it('needs a real start time', () => {
    expect(announcementErrors(value({ startsAt: '' })).startsAt).toBe('請選擇開始顯示的時間');
    expect(announcementErrors(value({ startsAt: '2026-02-30T10:00' })).startsAt).toBeDefined();
  });

  it('wants the end after the start, not equal to it', () => {
    const same = announcementErrors(value({ endsAt: '2026-12-12T10:00' }));
    expect(same.endsAt).toBe('結束時間要晚於開始時間');
    expect(announcementErrors(value({ endsAt: '2026-12-12T09:59' })).endsAt).toBeDefined();
    expect(announcementErrors(value({ endsAt: '2026-12-12T10:01' })).endsAt).toBeUndefined();
    expect(announcementErrors(value({ endsAt: '' })).endsAt).toBeUndefined();
  });

  it('has no errors for a good value', () => {
    expect(announcementErrors(value())).toEqual({});
  });
});

describe('valueOf and blankValue', () => {
  it('prefills every field in Taipei time', () => {
    const a = create(AnnouncementSchema, {
      id: 'a1',
      title: 'T',
      body: 'B\nC',
      pinned: true,
      startsAt: timestampFromDate(at('2026-11-13T16:30:45Z')),
      endsAt: timestampFromDate(at('2026-12-15T03:00:00Z')),
    });
    expect(valueOf(a)).toEqual({
      title: 'T',
      body: 'B\nC',
      pinned: true,
      startsAt: '2026-11-14T00:30',
      endsAt: '2026-12-15T11:00',
    });
  });

  it('leaves the end empty when there is none', () => {
    expect(valueOf(ann('2026-11-10T04:00:00Z')).endsAt).toBe('');
  });

  it('starts a new one at the current minute', () => {
    expect(blankValue(at('2026-12-12T02:07:59Z'))).toEqual({
      title: '',
      body: '',
      pinned: false,
      startsAt: '2026-12-12T10:07',
      endsAt: '',
    });
  });
});

describe('announcementPayload', () => {
  it('creates with the trimmed title and the times read as Taipei time', () => {
    const p = announcementPayload(
      value({
        title: '  新公告  ',
        body: '內文\n第二行',
        pinned: true,
        endsAt: '2026-12-13T10:00',
      }),
      null,
    );
    expect(p.title).toBe('新公告');
    expect(p.body).toBe('內文\n第二行');
    expect(p.pinned).toBe(true);
    expect(timestampDate(p.startsAt).toISOString()).toBe('2026-12-12T02:00:00.000Z');
    expect(timestampDate(p.endsAt!).toISOString()).toBe('2026-12-13T02:00:00.000Z');
  });

  it('sends no end when the field is empty', () => {
    expect(announcementPayload(value(), null).endsAt).toBeUndefined();
  });

  it('sends the original timestamps back for times the user did not change', () => {
    const a = create(AnnouncementSchema, {
      id: 'a1',
      title: 'T',
      startsAt: timestampFromDate(at('2026-12-12T02:00:45.123Z')),
      endsAt: timestampFromDate(at('2026-12-13T02:00:30.500Z')),
    });
    const p = announcementPayload({ ...valueOf(a), title: '改過的標題' }, a);
    expect(p.startsAt).toBe(a.startsAt);
    expect(p.endsAt).toBe(a.endsAt);
    expect(p.title).toBe('改過的標題');
  });

  it('reads a changed time from the field', () => {
    const a = ann('2026-12-12T02:00:45.123Z', '2026-12-13T02:00:30.500Z');
    const p = announcementPayload(
      { ...valueOf(a), startsAt: '2026-12-12T11:00', endsAt: '2026-12-14T11:00' },
      a,
    );
    expect(timestampDate(p.startsAt).toISOString()).toBe('2026-12-12T03:00:00.000Z');
    expect(timestampDate(p.endsAt!).toISOString()).toBe('2026-12-14T03:00:00.000Z');
  });

  it('clearing the end means no end', () => {
    const a = ann('2026-12-12T02:00:00Z', '2026-12-13T02:00:00Z');
    expect(announcementPayload({ ...valueOf(a), endsAt: '' }, a).endsAt).toBeUndefined();
  });

  it('judges an unchanged start with seconds against the end by the real instants', () => {
    // Start 10:00:45; an end typed as 10:00 is before it, although both read "10:00".
    const a = ann('2026-12-12T02:00:45Z', '2026-12-12T03:00:00Z');
    const v = { ...valueOf(a), endsAt: '2026-12-12T10:00' };
    expect(announcementErrors(v, a).endsAt).toBe('結束時間要晚於開始時間');
    expect(announcementErrors({ ...v, endsAt: '2026-12-12T10:01' }, a).endsAt).toBeUndefined();
  });
});
