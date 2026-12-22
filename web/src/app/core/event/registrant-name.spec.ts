import { describe, expect, it } from 'vitest';
import { registrantName } from './registrant-name';

describe('registrantName', () => {
  const user = {
    $typeName: 'buygo.v1.UserRef',
    id: 'u',
    displayName: 'Mia',
    avatarUrl: '',
  } as const;

  it('is the member’s display name', () => {
    expect(registrantName({ user, walkIn: false, walkInName: '' })).toBe('Mia');
    expect(registrantName({ user })).toBe('Mia');
    expect(registrantName({})).toBe('');
  });

  it('is a walk-in’s typed name, and 現場報名 once it is cleared (EV-04)', () => {
    expect(registrantName({ walkIn: true, walkInName: '小安' })).toBe('小安');
    expect(registrantName({ walkIn: true, walkInName: '' })).toBe('現場報名');
  });
});
