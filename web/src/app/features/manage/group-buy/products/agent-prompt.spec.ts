import { agentPrompt } from './agent-prompt';

describe('agentPrompt', () => {
  const text = agentPrompt({
    origin: 'https://buygo.example',
    title: '日本零食團購',
    id: 'g1',
    currency: 'JPY',
  });

  it('names the site, the guide, the group buy and its currency', () => {
    expect(text).toContain('網站：https://buygo.example\n');
    expect(text).toContain('說明文件：https://buygo.example/docs/api/README.md\n');
    expect(text).toContain('團購：「日本零食團購」，ID 是 g1，原始價格的幣別是 JPY。');
    expect(text).toContain('幣別不是 JPY 的');
  });

  it('asks for a dry run first and for the organizer to decide what is unsure', () => {
    expect(text).toContain('一律先試跑（dryRun），沒有錯誤才正式送出');
    expect(text).toContain('和現有商品像是同一項的');
    expect(text).toContain('除了新增商品，不要修改或刪除任何東西。');
  });

  it('asks for the description and for the wording of the page', () => {
    expect(text).toContain('\n- 介紹（取網頁上開頭的一兩句就好）\n');
    expect(text).toContain('\n- 原始價格（網頁上的 JPY 金額；只有各規格的價格時，填最低的那個）\n');
    expect(text).toContain('名稱、介紹與規格照網頁上的原文寫，我說要翻譯才翻。');
  });

  it('tells an agent that cannot act to say so', () => {
    expect(text).toContain('如果你沒辦法打開網頁或送出 HTTP 請求，請直接告訴我，不要假裝做了。');
  });

  it('ends where the organizer adds the addresses or the list', () => {
    expect(text.endsWith('要新增的商品（網址或清單）：\n')).toBe(true);
  });

  it('holds no access token', () => {
    expect(text).not.toMatch(/bgo_/);
    expect(text).toContain('存取權杖：我另外給你；還沒拿到的話，要呼叫 API 前跟我要。');
  });
});
