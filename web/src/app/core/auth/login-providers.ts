import { LoginProvider } from '../api/gen/buygo/v1/user_pb';

/** The three real login methods, in the order the login page lists them. */
export type LoginProviderName = 'discord' | 'line' | 'google';

export interface LoginProviderInfo {
  name: LoginProviderName;
  /** 登入方式 as users read it (GLOSSARY.md). */
  label: string;
  provider: LoginProvider;
}

export const LOGIN_PROVIDERS: readonly LoginProviderInfo[] = [
  { name: 'discord', label: 'Discord', provider: LoginProvider.DISCORD },
  { name: 'line', label: 'LINE', provider: LoginProvider.LINE },
  { name: 'google', label: 'Google', provider: LoginProvider.GOOGLE },
];

/** Label of any provider a `Me` can list, including the development fake login. */
export function providerLabel(provider: LoginProvider): string {
  if (provider === LoginProvider.DEV) return '假登入';
  return LOGIN_PROVIDERS.find((p) => p.provider === provider)?.label ?? '未知';
}
