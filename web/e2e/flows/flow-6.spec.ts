import { expect, test, type APIRequestContext } from '@playwright/test';
import { devLogin } from './seed-reset';

// End-to-end flow 6: a second click on 確認 on the 付款 tab must not confirm
// the payment that moves up into its place. A member reports two transfers on
// one order; the organizer double-clicks the first 確認 on a phone, with the
// second click 120 ms and 500 ms after the first. Exactly one payment is
// confirmed, the other still waits. Makes its own group buy, so it needs no
// seed reset.

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.GroupBuyService/${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

test('flow 6: a double click on 確認 confirms one payment', async ({ browser, baseURL }) => {
  test.setTimeout(120_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = Date.now().toString(36);
  const orgContext = await browser.newContext({ baseURL, viewport: { width: 390, height: 844 } });
  const organizer = await orgContext.newPage();
  await devLogin(organizer, `organizer6-${run}`, 'organizer');
  const id = (
    await rpc(organizer.request, origin, 'CreateGroupBuy', {
      settings: {
        title: `流程 6 付款確認 ${run}`,
        deadline: new Date(Date.now() + 15 * 24 * 60 * 60 * 1000).toISOString(),
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
        paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
        payment: { transferEnabled: true, transferInstructions: '玉山銀行（808）' },
        pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交' }],
      },
    })
  ).groupBuy.id as string;
  const product = (
    await rpc(organizer.request, origin, 'AddProduct', {
      groupBuyId: id,
      product: { name: '白色戀人 18 枚入', priceOriginal: '1490', specs: [{ name: '白巧克力' }] },
    })
  ).product as { specs: { id: string }[] };
  await rpc(organizer.request, origin, 'UpdateGroupBuyStatus', {
    id,
    status: 'LIFECYCLE_STATUS_OPEN',
  });

  for (const gap of [120, 500]) {
    // The member orders and reports two transfers.
    const name = `member6-${gap}-${run}`;
    const memberContext = await browser.newContext({ baseURL });
    const member = await memberContext.newPage();
    await devLogin(member, name, 'user');
    const order = (
      await rpc(member.request, origin, 'SaveMyOrder', {
        groupBuyId: id,
        items: [{ specId: product.specs[0].id, quantity: 3 }],
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: name },
        pickup: { type: 'PICKUP_TYPE_SELF' },
      })
    ).order as { id: string };
    const paidAt = new Date(Date.now() - 60_000).toISOString();
    for (const [amount, last5] of [
      [500, '11111'],
      [300, '22222'],
    ]) {
      await rpc(member.request, origin, 'AddMyPayment', {
        orderId: order.id,
        payment: { method: 'PAYMENT_METHOD_TRANSFER', accountLast5: last5, amount, paidAt },
      });
    }
    await memberContext.close();

    // The organizer double-clicks the first 確認 of that card.
    await organizer.goto(`/manage/g/${id}/payments`);
    const card = organizer.locator(`[data-order="${order.id}"]`);
    const firstName = { name: `確認 ${name} 的 NT$500` };
    const first = card.getByRole('button', firstName);
    await expect(first).toBeEnabled();
    await expect(card.getByRole('button', { name: `確認 ${name} 的 NT$300` })).toBeEnabled();
    const pid = await card
      .locator('[data-payment]', { has: organizer.getByRole('button', firstName) })
      .getAttribute('data-payment');
    const box = await first.boundingBox();
    if (!box) throw new Error('確認 has no box');
    const x = box.x + box.width / 2;
    const y = box.y + box.height / 2;
    await organizer.mouse.click(x, y);
    await organizer.waitForTimeout(gap);
    await organizer.mouse.click(x, y);

    // Exactly one payment is confirmed: the one that was on screen. The wait
    // gives a second request time to land before the server is asked.
    await expect(first).toHaveCount(0);
    await organizer.waitForTimeout(1_500);
    const saved = (await rpc(organizer.request, origin, 'GetOrder', { orderId: order.id }))
      .order as { payments: { amount: string; status: string }[] };
    const status = (amount: string) => saved.payments.find((p) => p.amount === amount)?.status;
    expect(saved.payments).toHaveLength(2);
    expect(status('500')).toBe('PAYMENT_RECORD_STATUS_CONFIRMED');
    expect(status('300')).toBe('PAYMENT_RECORD_STATUS_PENDING');

    // The row stays where it was, says 已確認 and has no button; the other still waits.
    const row = card.locator(`[data-payment="${pid}"]`);
    await expect(row).toContainText('已確認');
    await expect(row.getByRole('button')).toHaveCount(0);
    const under = await organizer.evaluate(
      ([px, py]) =>
        document.elementFromPoint(px, py)?.closest('[data-payment]')?.getAttribute('data-payment'),
      [x, y],
    );
    expect(under).toBe(pid);
    await expect(card.getByRole('button', { name: `確認 ${name} 的 NT$300` })).toBeEnabled();
  }
  await orgContext.close();
});
