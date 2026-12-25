import { signal, type Type } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { AuthService } from '../../core/auth/auth.service';
import { PrivacyPageComponent } from './privacy-page.component';
import { TermsPageComponent } from './terms-page.component';

const FORM = 'https://forms.example/a';

function render(page: Type<unknown>, contactUrl: string): HTMLElement {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AuthService, useValue: { contactUrl: signal(contactUrl) } },
    ],
  });
  const fixture = TestBed.createComponent(page);
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

describe('privacy and terms pages', () => {
  for (const [page, title] of [
    [PrivacyPageComponent, '隱私權政策'],
    [TermsPageComponent, '服務條款'],
  ] as const) {
    it(`${title}: one heading and the deployment's contact address in a new tab`, () => {
      const el = render(page, FORM);
      expect([...el.querySelectorAll('h1')].map((h) => h.textContent)).toEqual([title]);
      const link = el.querySelector<HTMLAnchorElement>(`a[href="${FORM}"]`);
      expect(link?.target).toBe('_blank');
      expect(link?.rel).toBe('noopener noreferrer');
    });

    it(`${title}: says so when the contact address has not arrived`, () => {
      const el = render(page, '');
      expect(el.querySelector('a[target="_blank"]')).toBeNull();
      expect(el.textContent).toContain('目前讀不到聯絡方式');
    });
  }

  it('隱私權政策: calls what an organizer adds or takes off an order 加減項, with its description', () => {
    const text = render(PrivacyPageComponent, FORM).textContent ?? '';
    expect(text).toContain(
      '主辦人在訂單上加或減的金額（加減項），和他寫給你看的說明也會記在訂單上',
    );
    expect(text).not.toContain('調整過的金額');
  });

  it('隱私權政策: says that a restore from a backup brings deleted data back, and what follows', () => {
    const text = render(PrivacyPageComponent, FORM).textContent ?? '';
    expect(text).toContain('萬一網站壞了要從備份還原，備份之後才清掉的資料會跟著回來');
    expect(text).toContain('還原後我們會把這些使用者再刪除一次');
    expect(text).toContain('只有一種情況做不到');
    expect(text).toContain('我們無從得知最後一次備份之後有誰刪除過');
  });

  it('隱私權政策: says the rejection reasons are cleared and the adjustment descriptions stay', () => {
    const text = render(PrivacyPageComponent, FORM).textContent ?? '';
    expect(text).toContain('帳號後五碼與付款被退回時寫給你的退回原因');
    expect(text).toContain('加減項說明也跟著金額留著');
  });

  it('隱私權政策: says who sees your name when you claim in a bundle or own one', () => {
    const text = (render(PrivacyPageComponent, FORM).textContent ?? '').replace(/\s+/g, '');
    expect(text).toContain(
      '登入而且看得到那個團購的人：你認領了套組裡的哪些子項目，或你是哪一套的主人時，看得到你的名稱。',
    );
    expect(text).toContain('除此之外，其他參加的人看不到你的訂單、報名、聯絡方式與收件資料。');
  });

  it('隱私權政策: says the covers and product photos a person uploaded stay', () => {
    const text = render(PrivacyPageComponent, FORM).textContent ?? '';
    expect(text).toContain('你上傳的封面圖、商品圖與規格圖是團購或活動的內容，會跟著它們留著');
  });

  it('隱私權政策: says what a confirmation letter records about who asked, and that it stays a while', () => {
    const text = (render(PrivacyPageComponent, FORM).textContent ?? '').replace(/\s+/g, '');
    expect(text).toContain('確認信的紀錄另外有要求者的登入方式與本站使用者編號的雜湊值');
    expect(text).toContain('刪除自己的資料時不會跟著刪除，仍留到那次清理');
  });

  it('隱私權政策: says what a chat service reads for a link preview, and that it may keep a copy', () => {
    const text = (render(PrivacyPageComponent, FORM).textContent ?? '').replace(/\s+/g, '');
    expect(text).toContain('LINE、Facebook、Discord這類服務貼上團購或活動的連結時');
    expect(text).toContain('所有人都看得到的名稱、主辦人名稱、日期、地點與封面圖');
    expect(text).toContain('並可能自己留一份；之後改了或刪了，它那一份不一定會跟著變');
  });

  it('隱私權政策: says what goes to a Discord channel, and that its address is cleared with the rest', () => {
    const text = (render(PrivacyPageComponent, FORM).textContent ?? '').replace(/\s+/g, '');
    expect(text).toContain('它的名稱和頁面連結會發到那個頻道');
    expect(text).toContain('訊息裡沒有任何成員的資料');
    expect(text).toContain('轉帳說明與Discord頻道網址，會立刻清掉');
  });
});
