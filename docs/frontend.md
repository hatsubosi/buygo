# 前端架構與畫面對照

> 給實作前端的人：資料夾怎麼放、每個路由長哪個畫面、打哪些 RPC、顏色與尺寸用什麼。
> 這份、[domain-rules.md](domain-rules.md)、[algorithms.md](algorithms.md)、[decisions.md](decisions.md)、[schema.sql](schema.sql) 加上 `proto/buygo/v1/`（API 契約）就是準則；規則改了，同一個提交裡改這份文件。
> 上線後才會做的延伸項目不在這份的範圍內，第一版不要做。

## 設計變數

全部定義成 CSS 變數（放在 `web/src/styles/tokens.css`），元件只用變數，不寫死色碼。顏色有淺色與深色兩組，變數名稱相同、值不同；其餘變數兩組共用。

| 變數 | 淺色 | 深色 | 用途 |
|---|---|---|---|
| `--bg` | `#f1f2f6` | `#0c0f2b` | 頁面底色 |
| `--surface` | `#ffffff` | `#151a40` | 卡片、底部固定列 |
| `--surface-sunken` | `#e9ebf2` | `#232750` | 表格的分組列、低調的標籤底、停用欄位的底 |
| `--line` | `#d5d8e6` | `#2b3166` | 細的分隔線、卡片的框、未選取的標籤底 |
| `--edge` | `#14193d` | `#7f88c9` | 粗的框：輸入框、按鈕、數量加減 |
| `--text` | `#14193d` | `#eceefb` | 主要文字 |
| `--text-muted` | `#565c80` | `#a6acd2` | 次要文字 |
| `--text-disabled` | `#8a8fae` | `#6c73a3` | 停用 |
| `--accent` | `#2a3bd0` | `#aab4ff` | 主色：主要按鈕、連結、選取的框。只用在動作與選取，不當狀態色 |
| `--accent-hover` | `#1f2ca3` | `#c9cfff` | 主要按鈕滑過的底、選取底上的文字 |
| `--on-accent` | `#ffffff` | `#0c0f2b` | 主色底上的文字 |
| `--selected` | `#e8eafb` | `#232a6e` | 選取項目的底、進行中的標籤底 |
| `--ok` | `#0e7a4b` | `#6fdca6` | 已完成 |
| `--ok-bg` | `#ddf3e6` | `#11382b` | 上一項的底 |
| `--warn` | `#7a4f00` | `#ffd76a` | 要處理的事、即將截止、部分付款 |
| `--warn-bg` | `#ffefa6` | `#3b3008` | 上一項的底 |
| `--danger` | `#b8233a` | `#ff93a3` | 失敗、登出、破壞性動作；也是它們的文字色 |
| `--danger-bg` | `#ffd9e0` | `#47131e` | 上一項的底 |
| `--focus-ring` | `#c9cef8` | `#5560d8` | 正在輸入的欄位外面那一圈 |
| `--scrim` | `rgb(10 13 40 / 0.55)` | `rgb(0 0 0 / 0.6)` | 對話框後面的遮罩 |
| `--discord` | `#5865f2` | 同左 | Discord 登入按鈕（文字 `--on-discord`，白色） |
| `--line-brand` | `#06c755` | 同左 | LINE 登入按鈕（文字 `--on-line-brand`，`#052e16`；框 `--line-brand-edge`，`#04983f`） |

- **哪一組**：`<html>` 上的 `data-theme` 是 `light` 或 `dark`，深色那一組寫在 `:root[data-theme='dark']`。預設跟著裝置的設定（`prefers-color-scheme`），裝置改了畫面跟著改；
  也可以固定成淺色或深色，這個選擇只記在這個裝置的瀏覽器裡（`localStorage` 的 `buygo.theme`），不存在帳號上。
  `web/public/theme-init.js` 在畫面出來之前就把 `data-theme` 設好（網站的 CSP 不允許寫在頁面裡的程式，所以是獨立的檔案），重新整理時不會先閃另一組；
  程式啟動後由 `core/layout/theme.ts` 接手。
- **對比**：`web/scripts/check-contrast.mjs` 讀 `tokens.css`，兩組都檢查文字與底色 4.5:1 以上、控制項的框 3:1 以上；CI 會跑。多一種文字與底色的搭配時，加進它的清單。
- 字體：`'Barlow Semi Condensed', 'Noto Sans TC', system-ui, sans-serif`。Barlow 沒有中文，所以數字與英文是 Barlow、中文是 Noto Sans TC；內文字重 500，頁面標題（`h1`）900。數字用 `font-variant-numeric: tabular-nums`。兩種字都從 Google Fonts 載入（`index.html`）。
- 字級：內文手機與電腦都是 15px、行高 1.6；能打字或選擇的欄位（輸入框、下拉選單、數量加減的數字）在手機一律 16px（`--input-font-size`；小於 16px 時 iOS Safari 一聚焦就放大頁面），電腦維持 15px 或跟著內文；頁面標題 19px（手機）與 22px（電腦）；大數字（倒數、金額）22 到 34px，電腦版主打卡片 64px。
- 圓角：輸入與按鈕 8px；卡片 6px；對話框 14px；標籤 4px；膠囊形篩選鈕 999px。
- 間距：手機頁面左右 16px、卡片內 12 到 14px；電腦頁面內容寬度上限 1320px、左右 24px（`--page-max`、`--page-gutter`，768 起算電腦）。
- 所有可點的東西高度至少 44px。
- 沒有圖片時（`app-product-image`）：首頁的大卡片與下面清單的卡片用漸層底（`--cover-gradient`：從 `--cover-solid-2`、`--cover-solid-1` 到 `--surface` 的放射漸層，兩組顏色各自成立）；
  其他地方（商店的商品卡、商品頁、管理端的封面與商品圖）一律用單色，每個項目有自己的一色：同一個項目永遠是同一色，
  從六個變數 `--cover-solid-1` 到 `--cover-solid-6` 依項目 ID 選（`shared/utils/cover-colour.ts`；商品用商品 ID，團購與活動用各自的 ID）。
  還沒有 ID（正在新增、尚未儲存）的用 `--surface-sunken`。六色在淺色那一組是淡的紙色、深色那一組是暗的；壓在上面的字用 `--on-cover`，六色都有 4.5:1 以上的對比。
  即將截止的大卡片只換邊框顏色，底圖不變。
- 不用表情符號當圖示；圖示用內嵌 SVG，線條寬 2 到 2.2。

### 狀態的顏色

狀態標籤只用上面的變數，一律照這張表，全站一致。

| 狀態 | 底 | 文字 |
|---|---|---|
| 商品狀態：未下單 | `--line` | `--text-muted` |
| 商品狀態：下單完成、海外抵達、海外發送 | `--selected` | `--accent-hover` |
| 商品狀態：國內抵達（可以出貨了） | `--warn-bg` | `--warn` |
| 商品狀態：發送完成 | `--surface-sunken` | `--text-muted` |
| 商品狀態：失敗 | `--danger-bg` | `--danger` |
| 付款狀態：尚未付款 | `--line` | `--text-muted` |
| 付款狀態：部分付款 | `--warn-bg` | `--warn` |
| 付款狀態：已付清 | `--selected` | `--accent-hover` |
| 付款狀態：溢付 | `--selected` | `--accent-hover` |
| 出席：到齊 | `--selected` | `--accent-hover` |
| 出席：還沒到齊（含 0） | `--line` | `--text-muted` |
| 團購狀態：草稿、已封存 | `--line` | `--text-muted` |
| 團購狀態：開放中 | `--selected` | `--accent-hover` |
| 團購狀態：已截止 | `--surface-sunken` | `--text-muted` |
| 公告：顯示中 | `--selected` | `--accent-hover` |
| 公告：還沒開始 | `--warn-bg` | `--warn` |
| 公告：已結束 | `--surface-sunken` | `--text-muted` |
| 費用：預估中 | `--warn-bg` | `--warn` |
| 費用：已確定分攤 | `--selected` | `--accent-hover` |
| 費用：主辦人吸收（不分攤） | `--line` | `--text-muted` |

## 技術做法

- Angular 22、獨立元件、`ChangeDetectionStrategy.OnPush`、Signals。變更偵測用有 zone 的（`app.config.ts` 的 `provideZoneChangeDetection`），沒有改成無 zone。
- **樣式**：保留 Tailwind 當工具類別，但在設定檔把顏色、圓角對應到上面的 CSS 變數（例如 `bg-surface`、`text-muted`）；
  樣板裡不可以再出現寫死的色碼（`bg-[#0a0a0a]` 這種）。沒有 `postcss.config.js`。
  Tailwind 用 4（2026-12-07 升級）：設計變數對應寫在 `src/styles.css` 的 `@theme inline`，沒有 `tailwind.config.js`；
  Angular 透過 `.postcssrc.json` 載入 `@tailwindcss/postcss`（Angular 不讀 `postcss.config.js`）。
- **元件庫**：不導入整套現成的。對話框與底部滑出面板用 `@angular/cdk/dialog`（底部面板是同一個服務加一個貼底的樣式），下拉選單用原生 `<select>`；外觀自己寫。
  只有在 Angular 的官方文件把 `@angular/cdk/dialog` 標成已棄用時才要重新考慮。
- **表單**：一律用同一種做法：Reactive forms（`FormGroup`、`FormControl`），全站一致。
- **資料層**：維持「每個領域一個 service，對外是唯讀的 signal 加方法」。現有的 `core/groupbuy`、`core/event`、`core/manager`、`core/auth` 保留結構、配合新契約改寫。
  - 連線設定改成帶 Cookie（`credentials: 'include'`），拿掉在標頭放 token 的攔截器與 `localStorage`（`localStorage` 現在只記外觀的選擇，見「設計變數」）。
  - 啟動時呼叫 `GetMe` 取得登入狀態；路由守衛等這個結果，不再同步讀 `localStorage`。
  - 付款狀態、差額、能不能改、能不能取消，一律用後端回傳的值，前端不自己算。已存訂單與報名的金額（商品金額、運費、折扣、加減項、應付金額）也一律用後端回傳的值。
  - 前端只在兩種情況算金額，而且都要讓人看得出那不是定案的數字：
    - 儲存之前的估計，畫面上寫「估計」：購物車與結帳的商品金額與運費（`core/groupbuy/cart.ts` 的 `estimatedGoods`、`features/groupbuy/shop.ts` 的 `summaryLines`、`features/groupbuy/checkout.ts` 的 `shippingEstimate`），以及活動頁選座位時的小計、折扣與應付金額（`features/event/event-page.ts` 的 `estimate`、`discountFor`）。儲存之後，畫面換成後端回傳的訂單或報名金額，估計就不再顯示。
    - 編輯團購設定時的「試算」價格預覽（`core/groupbuy/price-convert.ts` 的 `convertPrice`），寫明實際價格以儲存後商品頁顯示的為準。
  - 已存訂單的單價乘數量（`features/manage/group-buy/orders/order-view.ts` 的 `itemPriceLines`，用在調整訂單頁與交貨頁）是顯示用的小計，兩個數字都是後端回傳的；它不是訂單金額，訂單金額看後端的欄位。
- **購物車**：選商品時的數量是畫面上的暫存狀態（一個 signal：`規格 ID → 想要的總數量`），商品清單與商品詳情共用同一份。
  進入團購頁時用「我的訂單」的現有數量初始化；送出時整份交給 `SaveMyOrder`。
- **時間**：一律用 `web/src/app/shared/utils/local-time.ts` 的函式，各頁不自己算。
  - 一般時間（截止、付款、公告等）照裝置的時區顯示與輸入；活動與活動項目的開始、結束時間照活動的時區（EV-06）。首頁問候語照裝置時間。
  - 預設時區由 `GetMe` 回傳（`default_time_zone`），回來之前當成 `Asia/Taipei`。
  - 有幾點幾分的時間，在那個時刻，顯示用的時區和預設時區或裝置時區的時差不同時，後面加註「（GMT+9）」；時差相同（例如台北與香港）就不加。只有日期的不加註。一段時間只在最後加註一次。
  - 輸入框：截止時間的說明固定寫出時區（「台北時間」）；其他輸入框在裝置時區和預設時區不同時才寫。活動的開始與結束時間寫活動的時區。預設時區只寫名稱，其他時區寫「日本時間（Asia/Tokyo）」。
  - 日光節約時間：不存在的時間（往前撥的那一小時）當成沒填對；重複的時間（往回撥的那一小時）取較早的一個。沒改過的輸入框存回原本的時刻，不重新換算。
  - 端對端測試固定瀏覽器時區是 `Asia/Taipei`（`playwright.config.ts`）。
- **錯誤**：未登入 → 導到登入頁並帶回來的路徑；其他錯誤顯示在出錯的操作旁邊，並保留使用者已輸入的內容。數量不足的錯誤要說出還剩多少。
- **每個畫面都要有**：載入中、沒有資料、出錯三種狀態；手機寬度（390）與電腦寬度（1360）都正常。
- **外部內容**：
  - 使用者輸入的文字（公告、注意事項、說明、轉帳說明、備註）一律用插值當純文字顯示，保留換行用 `white-space: pre-line`；不可以用 `[innerHTML]` 或 `bypassSecurityTrust*`。
  - 外部連結（來源連結、超商系統連結）用 `target="_blank" rel="noopener noreferrer"`，連結旁顯示它的網域，讓人看得出要去哪裡。
  - 外部圖片加 `referrerpolicy="no-referrer"`。

## 資料夾

```
web/src/
  styles/tokens.css、base.css
  app/
    core/        api（產生的程式，不手改）、auth、groupbuy、event、manager、home、upload、layout
    shared/ui/   按鈕、輸入、選擇、核取、分段切換、狀態標籤、數量加減、對話框、底部面板、
                 提示訊息、頁面外框、金額列、空狀態、載入中
    features/
      home/  auth/  profile/  orders/（我的訂單）
      groupbuy/（團購頁、商品詳情、取貨與聯絡、確認送出、回報付款、到貨後選取貨）
      event/（活動頁與報名）
      manage/（我經營的、團購管理的各分頁、活動管理的各分頁）
      admin/（使用者、所有團購、所有活動、模板、公告）
```

共用元件先做這幾個，其餘在第一次需要時才抽出來：按鈕（主要、次要、文字、危險）、文字輸入、選擇、核取與單選、分段切換、
狀態標籤（付款狀態、商品狀態、團購狀態各有固定的顏色）、數量加減、對話框、底部面板、提示訊息、狀態提示區塊（開放中、最後 24 小時、已截止）。

## 共用元件的規格

每個共用元件只有一種長相與一種行為，所有畫面共用；畫面不可以自己再做一個類似的。分成三組：導覽與登入狀態；按鈕、輸入、標籤；提示訊息、對話框、底部面板、載入中、沒有資料、出錯。

### 登入狀態

- 啟動時 `GetMe` 還沒回來：顯示外框（導覽的位置留著、項目先不顯示）與內容區的載入中，**不可以先閃一下訪客的畫面**。路由守衛等它回來才判斷。
- 訪客（沒登入）：電腦版導覽的項目是「首頁、我的訂單」，最右邊頭像的位置換成「登入」按鈕（次要按鈕）；手機底部導覽是「首頁、我的訂單、個人」。
  訪客點「我的訂單」或「個人」會被導到 `/login`，登入後回到原本要去的那一頁。
- 「誰看得到」是「登入的人」的團購與活動（GB-25、EV-07）：訪客打開它的連結（`/g/:id`、`/g/:id/p/:productId`、`/e/:id`）時 `GetGroupBuy` 或 `GetEvent` 回 `Unauthenticated`，
  走上面「登入過期」同一條路（錯誤攔截器 → `AuthService.handleUnauthenticated`，沒有另一套）：導到 `/login?redirect=<目前的網址>`，登入後回到同一頁。等的時候頁面只有載入中的骨架，
  沒有團購或活動的任何內容，也不閃「讀取失敗」（`GroupBuyShop`、`EventPageStore` 遇到 `Unauthenticated` 不設錯誤）。以為自己登入了而實際已過期的人走一樣的路，另外顯示「登入已過期」；
  `handleUnauthenticated` 先清掉登入狀態，所以到了 `/login` 之後不會再導一次，不會繞圈。這種團購與活動不會出現在首頁（伺服器就不給），所以首頁沒有對應的處理。
- 已登入：電腦版最右邊是圓形頭像（顯示名稱的第一個字，底 `--line`、字 `--text`、直徑 44px），點了開一個小選單：第一列是顯示名稱（不可點），
  接著「個人」（到 `/me`）與「登出」（字用 `--danger`）。手機沒有頭像選單，登出在個人頁最下面。
- 登出：呼叫 `POST /auth/logout`（不是 RPC，見 A-13），成功後清掉記憶體裡所有使用者資料與 `sessionStorage` 裡暫存的選購數量、導到 `/`、顯示提示訊息「已登出」。
- 登入過期（任何 RPC 回 `Unauthenticated`，而前端以為自己是登入的）：清掉登入狀態，導到 `/login` 並帶回來的路徑，顯示提示訊息「登入已過期，請重新登入」。
  選購中的數量暫存到 `sessionStorage`（記下是哪位使用者選的；訪客選的算誰都可以），回來後只還原給同一位使用者；其他表單不特別保留。同一時間多個請求都回 `Unauthenticated` 時只導一次、只顯示一則。
- 被停權：請求回 `SUSPENDED` 的錯誤（錯誤攔截器），或登入後被導回 `/login?error=suspended` 時，清掉登入狀態，停在 `/login`，登入頁上方顯示一塊 `--danger-bg` 底的說明「這位使用者已被停權，無法登入」。不用提示訊息（它會消失）。
  登入頁對其他 `error` 代碼（A-13 的表）也用同一個位置、同一種區塊顯示對應的一句話。
- 角色在使用中被改變（AU-07）：下一次 `GetMe` 或被拒絕的請求之後，導覽的項目跟著更新；人在沒有權限的頁面時依路由守衛的規則導回 `/`。
- 別的分頁換了人（登入的 cookie 是整個瀏覽器共用的）：分頁回到畫面（`visibilitychange` 變成 visible）或視窗重新取得焦點（`focus`；從上一頁快取回來是 `pageshow`）時呼叫一次 `GetMe`，離開（hidden、`blur`、`pagehide`）之後第一次回來才問，藏在背景時不問、不定時問。
  - 還是同一位使用者：什麼都不變，填到一半的內容都留著。
  - 換了另一位、變成沒登入、或原本是訪客而現在有人登入：清掉前一位的選購數量、`sessionStorage` 裡暫存的數量與下單草稿，重新載入同一個網址（記憶體裡的列表與表單一起清掉；能不能看由路由守衛決定），載入後顯示提示訊息「這個瀏覽器換了另一位使用者登入，頁面已重新整理」或「這個瀏覽器已登出，頁面已重新整理」。有未儲存修改的頁面這時不問「要離開嗎」。
  - 寫入的 RPC（名稱不是 `Get`、`List`、`Preview` 開頭的）一律先經過 `write-guard.interceptor.ts`：回來後的 `GetMe` 還沒回答時先等它，發現換了人之後一律在前端擋下（`Aborted`，不送出）。
  - `GetMe` 連不上時當成沒換人，什麼都不清。分頁一直在畫面上而且有焦點時，不會知道別人換了人；但要在別的分頁或視窗登入，這個分頁一定會先離開畫面或失去焦點。

### 導覽列

- 電腦：左邊是「BUYGO」字樣（連到 `/`），右邊依序是項目與頭像；使用中的項目粗體加 `--accent` 底線。標記：`<nav aria-label="主選單">`，使用中的項目 `aria-current="page"`；手機底部列是 `<nav aria-label="主要導覽">`。
- 手機：底部固定列，項目平均分配；使用中的項目字用 `--text` 粗體，其餘 `--text-muted`。有 3、4、5 個項目三種情況（一般、有經營的、系統管理員），順序固定是「首頁、我的訂單、我經營的、系統管理、個人」，沒有的就略過，5 個時字級不縮小、只縮間距。
- 導覽不顯示未讀數或紅點；要處理的事只在首頁的「我要處理的事」。
- 頁面往下捲時，電腦版導覽跟著捲走（不固定）；手機的底部導覽與各頁的底部固定列（例如結帳的送出列）固定在底部，內容區要留出它們的高度，最後一個元素不可以被蓋住。

### 按鈕

- 四種：主要（底 `--accent`、字 `--on-accent`、粗體）、次要（透明底、`--line` 框、字 `--text`）、文字（沒有框與底、字 `--accent`，滑過 `--accent-hover`）、
  危險（透明底、`--danger` 框、字 `--danger`）。一個畫面或一個對話框裡主要按鈕最多一個。
- 高度：手機上頁面主要的那一顆 48px、寬度撐滿（2026-12-07 開發者定案），其餘 44px；電腦一律 44px、寬度隨文字。圓角 8px。文字不換行。
- 狀態：滑過（主要按鈕底變 `--accent-hover`；次要與危險的底變 `--surface-sunken`）、鍵盤焦點（2px `--accent` 外框、與按鈕間隔 2px；所有可聚焦的元件都用這個）、
  停用（底 `--line`、字 `--text-disabled`、沒有框，游標不變手指）、送出中（保留原本的文字、前面加一個轉圈、按鈕停用，避免重複送出）。
- 送出中的按鈕等 RPC 回來才恢復；不可以用固定時間。
- 危險按鈕上的字寫動作本身（「刪除」「取消訂單」「移除」），不寫「確定」。

### 輸入、選擇、核取、分段切換、數量加減

- 文字輸入與選擇：高 48px（電腦表格裡的可以 44px）、底 `--bg`、框 `--line`、圓角 8px。標籤在上方，12px、`--text-muted`。
  不用星號標必填；選填的欄位在標籤後面加「（選填）」，標籤本身以括號結尾時併成一組（「實際結匯匯率（只算獲利用，選填）」）。說明文字在欄位下方，13px、`--text-muted`。
- 狀態：焦點（框變 `--accent`）、錯誤（框變 `--danger`，欄位下方一行 13px 的 `--danger` 文字說明哪裡不對，取代說明文字）、停用（字 `--text-disabled`，底 `--surface-sunken`）。
- 驗證的時機：離開欄位時與送出時；輸入途中不跳錯誤。送出失敗時把焦點移到第一個出錯的欄位。後端回來的欄位錯誤顯示在同一個位置。
- 選擇用原生 `<select>`；核取與單選用原生的輸入加自己的外觀，可點範圍含文字、高度至少 44px。
- 分段切換（二到四個互斥的選項，例如現金與轉帳）：外層 `--surface-sunken` 底，選中的那一段底 `--accent`、字 `--on-accent`。
- 數量加減：減號、數字、加號三格，每格至少 44px；到下限時減號停用、到上限時加號停用並在下方說明原因（「每人限購 2」「只剩 3」）。數字可以直接輸入。訂單的一個規格、報名的一個項目最多 100,000（`MAX_ITEM_QUANTITY`，和其他上限取小的；成員與管理員代填都一樣），團購頁在它擋住時寫「最多 100,000」。

### 狀態標籤與狀態提示區塊

- 狀態標籤：圓角 8px、13px 粗體、不換行，顏色照上面「狀態的顏色」。不可點。
- 狀態提示區塊（團購頁最上方）：開放中（`--selected` 底、`--accent` 框）、最後 24 小時（`--warn-bg` 底、`--warn` 框）、已截止（`--surface-sunken` 底、`--line` 框）。

### 提示訊息（toast）

- **什麼時候用**：只用在「動作做完了，而畫面上沒有別的地方看得出來」的情況（已儲存、已複製、已送出、已登出），以及不屬於任何一個欄位或按鈕的失敗（連不上伺服器、登入過期）。
  **不用在**：欄位的驗證錯誤與某個操作的失敗（照「錯誤」那一條顯示在出錯的操作旁邊）、需要使用者決定的事（用對話框）、要留著看的資訊（寫在頁面上）。
- 兩種：一般（底 `--surface`、框 `--line`、字 `--text`，前面一個 `--accent` 的打勾圖示）與錯誤（底 `--danger-bg`、框 `--danger`、字 `--danger`）。沒有警告與資訊兩種。
- 位置：畫面下方置中，寬度最多 360px、左右至少留 16px。手機上在底部導覽或底部固定列的上方 12px；電腦距離視窗底部 24px。圓角 12px，內距 12px 16px。
- 停留：一般 4 秒；錯誤 8 秒並有一個關閉鈕。滑鼠停在上面或鍵盤焦點在上面時不計時。
- 同一時間只顯示一則，新的取代舊的。換頁時不清掉（登出後導回首頁的那一則要看得到）。
- 文字是一句話、不超過 20 個字、沒有句號；第一版不放動作按鈕（沒有「復原」）。
- 無障礙：一般用 `role="status"`、錯誤用 `role="alert"`；不搶走焦點。

### 對話框

- 用 `@angular/cdk/dialog`。背景遮罩 `--scrim`；對話框底 `--surface`、圓角 14px、內距 20px；標題 17px 粗體，右上角一個關閉鈕（44px）。
- 電腦三種寬度：確認用 480px、表單用 640px、寬的內容用 960px（重新計價）。高度隨內容，最多視窗高度的 85%，超過時內容區捲動、標題與按鈕列不動。
- 手機：確認類與 QR 用置中的對話框（左右各留 16px）；有選項或表單的一律用底部面板。
- 按鈕列在最下方，電腦靠右、手機等寬並排；次要的「取消」在左、主要或危險的在右。
- 關閉方式：關閉鈕、「取消」、Esc、點遮罩。**裡面有表單而且使用者已經輸入過東西時，點遮罩不關閉**（避免手滑丟掉輸入）；Esc 與關閉鈕照樣可以關。
- 送出中不能關；送出失敗時對話框留著，錯誤顯示在按鈕列上方（`--danger-bg` 底的一行），已輸入的內容保留。成功後關閉，必要時顯示提示訊息。
- 確認破壞性動作的寫法固定：標題寫動作（「刪除這筆付款紀錄？」），內文一兩句寫後果（會影響誰、能不能復原），按鈕是「取消」與一顆寫著動作的危險按鈕。
  不需要確認的：可以馬上改回來的事（切換開關、改數量）。需要確認的：刪除、取消訂單、移除報名、標失敗、封存、停權、改角色、確定分攤、套用重新計價。
- 焦點：開啟時落在第一個可輸入的欄位，沒有欄位就落在「取消」（破壞性確認不可以預設落在危險按鈕）；關閉後回到開啟它的那個元件。
- 同一時間最多一個對話框；對話框裡不再開對話框（需要第二步就在同一個對話框裡換內容）。

### 底部面板

- 同一個對話框服務，貼齊畫面底部：上方兩角圓角 14px，頂端一條 36×4px 的把手（只是視覺，不做拖曳關閉），最高 85% 視窗高度，內容超過時面板內捲動。
- 主要按鈕固定在面板底部，下方留出手機的安全區域（`env(safe-area-inset-bottom)`）。
- 關閉方式與對話框相同。只在手機寬度使用；同一個功能在電腦上是對話框或頁面上的區塊。

### 載入中、沒有資料、出錯

- 載入中：用骨架（和實際內容同形狀的 `--surface-sunken` 色塊，緩慢明暗變化），不用整頁的轉圈。等超過 300 毫秒才顯示骨架，避免閃一下。轉圈只用在按鈕裡。
  使用者設定了減少動態效果時（`prefers-reduced-motion`）骨架不閃動。
- 重新讀取已經有內容的畫面時，保留舊內容，不換回骨架。
- 沒有資料：在原本放列表的位置放一張卡片，置中一句話說明這裡為什麼是空的（「還沒有訂單」「沒有符合條件的訂單」），有下一步可做時加一顆按鈕（「去看開放中的團購」）；只有一個動作時用主要按鈕，「我經營的」那兩顆例外，用次要。不用插圖。
  「本來就沒有」與「篩選後沒有」的句子要不同，後者附「清除篩選」。
- 讀取出錯：同一個位置放一張卡片：「讀取失敗」加後端給的原因（沒有就不寫），一顆「再試一次」的次要按鈕。導覽與頁首照常顯示。
  找不到（`NotFound`）另外寫「找不到這個團購」「找不到這張訂單」並附回首頁的連結；不把「找不到」和「沒有權限」分開說（後端對沒有權限看的草稿也回找不到）。
- 連不上伺服器：操作失敗時在操作旁邊顯示「連不上伺服器，請再試一次」；不另外做全站的離線橫幅。

## 導覽

- 手機：底部固定導覽。訪客與一般使用者是「首頁、我的訂單、個人」；`GetMe.manages_anything` 為真時多「我經營的」；系統管理員再多「系統管理」（一律放在底部導覽，不放進個人頁）。
- 電腦：頂部導覽，項目相同。「系統管理」連到 `/admin`，`/admin` 直接轉到 `/admin/users`。
- 管理端的畫面內另有分頁列（到貨進度、訂單、付款、商品、費用與獲利、設定）。順序固定，沒有「總覽」。活動管理的分頁是：報名與出席、付款、設定。系統管理的分頁是：使用者、所有團購、所有活動、模板、公告。
- 手機上只有最上層的頁面（首頁、我的訂單、個人、我經營的）有底部導覽；其他頁面沒有，最上面第一行是回上一層的連結。
- 電腦上團購管理、活動管理的每一頁（含調整訂單、整批推進這類子頁）都保留頂部導覽、頁首（路徑、名稱、狀態標籤、截止時間）與分頁列；子頁在分頁列下方有回上一層的連結。
- 手機上團購管理的子頁（整批推進、出貨、調整訂單、替別人建單）不顯示頁首與分頁列，只有一個回上一層的連結（「到貨進度」或「訂單」）。
- 團購頁與活動頁上的「管理」按鈕只在回應的 `can_manage` 為真時顯示。
- 隱藏只是畫面上的處理；路由守衛也要擋，而後端一定會擋。
  守衛擋下時的去處固定：沒登入的導到 `/login`（登入後回到原本要去的網址）；已登入但沒有權限的（一般使用者開 `/manage/...`、不是系統管理員開 `/admin/...`）導回 `/`，不顯示錯誤頁。

### 換頁

- 捲動：進下一頁一律從最上面開始；按返回回到離開時的位置（內容讀回來、頁面夠長之後）。使用者自己捲動或按鍵後就不再幫他捲。
- 焦點：換頁後移到新頁面的標題（管理頁的分頁移到該分頁自己的標題）；出貨換到下一位、完成報名、選好取貨方式也一樣。第一次打開網站時不移。
- 瀏覽器標題：「頁面名稱・BuyGo」。團購頁、活動頁、商品頁直接用名稱（「日本零食團購・BuyGo」）；同一個團購或活動的其他頁面兩個都寫（「出貨・日本零食團購・BuyGo」），同時開好幾個分頁時才分得出來。
- 長表單（開新團購、開新活動、團購設定、活動設定）：儲存按鈕一直看得到，手機固定在畫面底部，電腦固定在頂端。有沒儲存的修改就離開時，跳出確認「還沒儲存，要離開嗎？」（取消／離開）；關掉或重新整理分頁由瀏覽器自己問。登出或登入過期時不問。
- 固定在底部的列：鍵盤焦點移到的東西要停在它上方，提示訊息也在它上方。

## 路由、畫面與 RPC 對照

### 使用者端

| 路由 | 畫面 | 主要 RPC |
|---|---|---|
| `/login` | 登入（按鈕順序：Discord、LINE、Google）；網址帶 `?error=` 時顯示對應的說明（代碼見 A-13 的「錯誤代碼」） | 導向 `/auth/{provider}/start` |
| `/privacy`、`/terms` | 隱私權政策、服務條款：不必登入；首頁與登入頁最下面有連結，旁邊是「原始碼」（AGPL 第 13 條；網址在 `core/layout/site-links.ts`）。寫的是程式實際的行為，資料的種類、誰看得到、保留時間有改時要一起改，並更新日期；聯絡網址來自 `BUYGO_CONTACT_URL` | `GetMe`（`contact_url`） |
| `/` | 首頁（「全部公告」是對話框，沒有路由）。大卡片是伺服器指定的那一項（`GetHomeFeatured`）；下面的清單不重複它，只列其餘的，標題寫「其餘 N 個」，所以只有一個開放中的團購時，團購清單是空的 | `ListAnnouncements`、`GetHomeFeatured`、`GetMyTodos`、`ListGroupBuys`、`ListEvents` |
| `/me` | 個人頁（含可複製的使用者 ID；「外觀」選跟隨系統、淺色或深色，選了就換、不用儲存，見「設計變數」；「存取權杖」的入口只給能產生權杖的人看，見 TK-04，一般使用者看不到）；網址帶 `?error=` 時顯示對應的說明（代碼見 A-13 的「錯誤代碼」） | `GetMe`、`UpdateMe`、`UnlinkIdentity`；綁定用 `POST /auth/{provider}/link`（回 `{"url": …}`，再導過去） |
| `/me/tokens` | 存取權杖 | `ListAccessTokens`、`CreateAccessToken`、`RevokeAccessToken` |
| `/me/delete` | 刪除自己的使用者資料：說明會清掉與會留下什麼；有擋住的事就逐筆列出、附連結，沒有才出現輸入名稱的確認（AU-15 到 AU-17） | `GetMyDeletionBlockers`、`DeleteMe` |
| `/orders` | 我的訂單列表 | `GetMyOrders`、`GetMyRegistrations` |
| `/g/:id` | 團購頁（選商品） | `GetGroupBuy`、`GetMyGroupBuyOrder` |
| `/g/:id/p/:productId` | 商品詳情 | 同上（共用狀態） |
| `/g/:id/notice` | 下單前的注意事項 | 無（同意帶在 `SaveMyOrder`） |
| `/g/:id/checkout` | 取貨與聯絡方式 | 無（暫存） |
| `/g/:id/confirm` | 確認送出 | `SaveMyOrder` |
| `/g/:id/order` | 我的訂單（單一團購） | `GetMyGroupBuyOrder`、`UpdateMyPickup`、`CancelOrder` |
| `/g/:id/order/pay` | 回報付款 | `AddMyPayment`、`UpdateMyPayment`、`DeleteMyPayment` |
| `/e/:id` | 活動頁與報名（可報名與修改；不能再改時唯讀；報到 QR 是對話框） | `GetEvent`、`GetMyEventRegistration`、`SaveMyRegistration`、`CancelRegistration` |
| `/e/:id/pay` | 回報付款（活動；版面同團購的回報付款） | `AddMyRegistrationPayment`、`UpdateMyRegistrationPayment`、`DeleteMyRegistrationPayment` |
| `/invite/:token` | 接受管理員邀請（要登入）：先查邀請，標題「接受管理員邀請？」，下面寫「<邀請人> 邀請你成為「<團購或活動的名稱>」的管理員」與接受後能做什麼；失效的邀請（不存在、已撤銷、過期、用過）顯示失效說明、沒有「接受」鈕；按「接受」才用掉邀請，成功後導到那個團購或活動的設定頁 | `GetManagerInvite`、`AcceptManagerInvite` |
| `/checkin/:code` | 掃報到 QR 後的頁面（經營者用） | `GetRegistrationByCheckinCode`、`SetAttendance`、`AddRegistrationPayment` |

團購頁的規則：
- 商品一列一個；規格直接列在商品下方，不必點開就能加減。
- 沒有變體的商品（唯一的規格 `is_default` 為真、名稱是空字串）不顯示規格的選擇與名稱，數量加減直接放在商品那一列；管理端的商品編輯也不顯示規格清單，只顯示數量上限與每人限購（[A-1e](algorithms.md)）。
- 一項商品的規格名稱都不超過 6 個字時排兩欄（電腦三欄）；只要有一個超過就一列一個，名稱最多兩行。門檻是常數，之後好調。
- 每個規格顯示剩餘數量、「已售完」（活動項目才寫「已額滿」）、有設才顯示的「每人限購 N」。加到上限時加號停用。
- 頁首的狀態提示區塊：開放中（主色）、最後 24 小時（琥珀色，顯示剩幾小時幾分）、已截止（灰色，不能再選）。
- 選了數量的規格格子亮起來（`--selected` 底、`--accent` 框）；沒有變體的商品沒有格子，整張商品卡亮起來。
- 下一步的按鈕寫它會打開的那一頁：「下一步：注意事項」或「下一步：取貨與聯絡」。
- 手機底部固定一條：件數、金額、下一步。電腦是右側固定的摘要欄，寬度不到 900 時改成底部固定列。
- 取貨、確認、我的訂單這些步驟在電腦上是置中的單欄，寬度上限 640。
- 取貨方式出現的每個地方（取貨頁、確認頁、到貨後選取貨、我的訂單、管理端的訂單列表、調整訂單、出貨頁）都顯示主辦人寫的備註（`PickupOption.note`、`Order.pickup_note`，有才顯示，純文字）。
- 團購的選取貨方式時機是「貨到國內後」時，跳過 `/g/:id/checkout` 的取貨區塊，只留聯絡方式；成員之後在 `/g/:id/order` 選，到貨前也可以先選（PK-04）。
- 成員不能取消訂單、或不能修改也不能取消時，按鈕下面寫原因與主辦人是誰；取消的條件照 A-3c 的順序寫第一個不符合的。
- 「主辦人聯絡方式」（GB-23）：訂單頁（有訂單的人，鎖住與否都顯示）顯示在「請聯絡主辦人（名字）」那一句旁邊；團購頁 `/g/:id` 只在可見度是「所有人」時顯示，
  經營者與有訂單的人也拿得到「已下單的人」才看得到的那組，但不顯示在團購頁。沒填或後端沒給時整區不出現，「請聯絡主辦人（名字）」照舊。一列是稱呼，接著「LINE · 帳號」，純文字。

活動頁的規則：
- 已報名的人先看到自己的報名：報了的項目與名額數、聯絡方式一行、付款紀錄、「修改報名」與「取消報名」。
- 按「修改報名」整頁換成表單（標題「修改報名」），底部是「取消」與「儲存修改」；聯絡方式仍是一行，按「修改」才攤開。「取消」丟掉沒儲存的修改，回到報名內容。
- 每人限一個名額的項目，點卡片任何地方都能選或取消。
- 「主辦人聯絡方式」（EV-05）：已報名的人，或可見度是「所有人」時任何人，在頁面最下面看到；經營者沒報名時，「已報名的人」才看得到的那組不顯示。
- 不能修改或取消時寫原因與主辦人是誰：「主辦人不開放自行修改或取消報名」、「報名已截止，無法修改或取消報名」、「已經有人到場」、「主辦人已經確認收到付款」。

### 管理端

| 路由 | 畫面 | 主要 RPC |
|---|---|---|
| `/manage` | 我經營的 | `ListManagerGroupBuys`、`ListManagerEvents` |
| `/manage/g/new` | 開新團購（含常用管理員的勾選區） | `CreateGroupBuy`、`ListRateRoundingTemplates` |
| `/manage/g/:id/settings` | 團購設定（含常用管理員與管理員退出） | `GetGroupBuy`、`UpdateGroupBuy`、`UpdateGroupBuyStatus`、`CreateManagerInvite`、`RevokeManagerInvite`、`RemoveManager`、`DeleteGroupBuy`、`TransferGroupBuy`、`LookupUser`、常用管理員四個（`ListFavoriteManagers`、`AddFavoriteManager`、`RemoveFavoriteManager`、`AddManagersFromFavorites`） |
| `/manage/g/:id/products` | 商品管理 | `AddProduct`、`UpdateProduct`、`DeleteProduct`、`ListSpecTemplates`、`UploadImage` |
| `/manage/g/:id/progress` | 到貨進度（單一規格推進或標記失敗成功後，電腦的面板和手機的底部面板一樣會關閉） | `GetSpecSummary`、`PreviewAdvance`、`AdvanceStatus`、`FailSpecItems` |
| `/manage/g/:id/progress/batch` | 整批推進（主要操作） | 同上 |
| `/manage/g/:id/orders` | 訂單列表 | `ListGroupBuyOrders` |
| `/manage/g/:id/orders/new` | 替還沒有訂單的人建單：貼上使用者 ID → 確認名字 → 進入調整訂單的畫面 | `LookupUser`、`AdjustOrder` |
| `/manage/g/:id/orders/:orderId` | 調整訂單與加減項 | `GetOrder`、`AdjustOrder`、`AddOrderAdjustment`、`UpdateOrderAdjustment`、`DeleteOrderAdjustment`、`AddOrderPayment`、`ConfirmPayment`、`RejectPayment`、`FailOrderItem`、`SetOrderPickup` |
| `/manage/g/:id/orders/:orderId/deliver` | 以人為單位出貨（含「海外交付」開關，IT-16） | `GetOrder`、`MarkOrderDelivered`、`AddOrderPayment`、`ListGroupBuyOrders`（找下一位） |
| `/manage/g/:id/payments` | 付款確認 | `ListGroupBuyOrders`（篩選待確認、未付清、應退、全部）、`ConfirmPayment`、`RejectPayment` |
| （批次建立商品） | 沒有畫面，只給 AI agent 用 | `BatchAddProducts` |
| `/manage/g/:id/costs` | 費用、分攤與獲利；重新計價是對話框（`Reprice`，沒有自己的路由） | `GetGroupBuy`、`UpdateGroupBuy`、`ListCosts`、`AddCost`、`UpdateCost`、`DeleteCost`、`PreviewCostShare`、`ConfirmCostShare`、`UnconfirmCostShare`、`RepriceOrders`、`GetProfitSummary` |
| `/manage/e/new`、`/manage/e/:id/settings` | 活動設定 | `CreateEvent`、`GetEvent`、`UpdateEvent`、`UpdateEventStatus`、`DeleteEvent`、`TransferEvent`、`CreateEventManagerInvite`、`RevokeEventManagerInvite`、`RemoveEventManager`、`AddEventManagersFromFavorites`、`ListFavoriteManagers`、`AddFavoriteManager`、`RemoveFavoriteManager`、`LookupUser` |
| `/manage/e/:id/registrations` | 報名名單與出席（含替還沒報名的人建立，做法同團購） | `GetEvent`、`ListEventRegistrations`、`AdjustRegistration`、`RemoveRegistration`、`SetAttendance`、`LookupUser` |
| `/manage/e/:id/payments` | 付款確認（活動；做法同團購的付款確認） | `ListEventRegistrations`（`payment_pending_only`、`not_fully_paid_only`、`overpaid_only`）、`GetEvent`（`pending_payment_count`）、`ConfirmRegistrationPayment`、`RejectRegistrationPayment`、`AddRegistrationPayment` |

管理端的規則：
- **整批推進是主要入口**：先選「從哪個狀態到哪個狀態」→ 列出在來源狀態有數量的規格，預設全選、數量預填為全部 → 確認。
  改過數量的列以琥珀色標示，並用 `PreviewAdvance` 顯示會分給誰、誰還沒輪到（回應裡有每筆明細的下單時間與數量）。
  「改成」的選項最後有一項「失敗」，選它時呼叫 `FailSpecItems`。
  等新的分配時，舊的留在原位變淡並寫「重新計算中」；數量清空重打時寫「還沒填數量」，也不收起來。按鈕旁寫「推進後不能退回」。
- 手機不用七欄表格：每個規格一列、只列出有數量的狀態；點一列從底部滑出推進面板。
- 訂單列表的篩選鈕（全部、有貨可出、未付清、還沒選取貨方式、待填超商資料）用 `filter_counts` 顯示數字（「全部」是鍵 0，A-18）。
- 出貨畫面：預設勾選所有國內抵達的明細；顯示還要向這個人收多少與「記一筆收款」。有還沒到國內的明細時，清單下面有「他在海外直接拿貨？」，按了才能勾那些明細（海外交付）。
  標記完成後先停在「已出貨給〈名字〉」，按鈕是「下一位：〈名字〉（N 件）」與「回訂單列表」；後面沒有人時繞回最早下單、還有貨可出的人。
- 第二下點擊不能落到下一筆：付款確認（團購與活動）、出貨畫面的待確認付款、設定頁的邀請連結，一筆送出後同一張卡片（邀請連結是整個清單）的按鈕全部停用，等到回應；
  成功後那一筆留在原位，寫「已確認」「已退回」或「已撤銷」、不再有按鈕，卡片也留著，即使已經不符合目前的篩選，直到換篩選、重新載入或離開頁面；失敗時那一筆照舊、按鈕恢復。
- 一頁最多一顆主要按鈕：調整訂單是「儲存」，出貨是「標記這 N 件為發送完成」，費用與獲利是「確定分攤」（每筆待確定的費用各一顆）。
- 封存滿 90 天、資料已清掉的訂單（判斷方式見 A-13b）：收件人的位置寫「收件資料已清掉（封存滿 90 天）」，轉帳的付款寫「後五碼 已清掉」；成員與管理端相同。下單帶入上次的取貨方式時跳過這種訂單。
  封存的按鈕旁與確認框寫明會清掉什麼（團購是收件資料與帳號後五碼，活動只有帳號後五碼）。
- 費用與獲利有還沒儲存的計價或匯率時，停用重新計價，旁邊寫「先儲存匯率再重新計價」。
- 電腦寬度時設定頁是多欄卡片，窄了自動變一欄。
- 團購設定與活動設定各有一區「主辦人聯絡方式（選填）」（GB-23、EV-05）：一列一個（稱呼、平台、帳號），最多 5 個，到 5 個時「新增聯絡方式」停用、旁邊寫「最多 5 個」；
  新的一列稱呼先填登入者的顯示名稱。有列時才出現「聯絡方式誰看得到」：團購是「已下單的人」（預設）與「所有人」，活動是「已報名的人」與「所有人」，「所有人」旁邊寫明「看得到這一頁的人都看得到」（這一頁設成「登入的人」時，訪客本來就進不來）。
- 團購設定與活動設定的「狀態與截止」（活動是「時間與狀態」）那張卡片最下面有「誰看得到」（GB-25、EV-07）：兩個單選，「所有人（會出現在首頁）」（預設）與「登入的人（要有連結，不在首頁）」；
  一個共用的區塊（`settings-blocks/visibility-block.ts`），和其他欄位一起儲存、算在「尚未儲存的變更」裡；新建時是「所有人」。字句就是上面兩句，不另外加說明。
  與「主辦人聯絡方式」裡的「聯絡方式誰看得到」是兩件事：那個管聯絡方式，在它自己的卡片裡。
- 寬度不到 768 時，管理端與系統管理的表格一律改成每列一張卡片（不用橫向捲動的表格）；
  例外是人多的兩個列表，每人只佔短短一列：訂單列表顯示名字、應付、付款狀態與「出貨」，點開看其他資料與「調整訂單」；使用者管理顯示名字、角色、狀態，點開底部面板改角色或停權。
  只有手機版面的頁面在電腦上置中、單欄、寬度上限 640。

### 系統管理

| 路由 | 畫面 | 主要 RPC |
|---|---|---|
| `/admin/users` | 使用者 | `ListUsers`、`UpdateUserRole`、`SetUserSuspended` |
| `/admin/group-buys`、`/admin/events` | 所有團購、所有活動（表格外觀同「我經營的」） | `ListAllGroupBuys`、`ListAllEvents` |
| `/admin/templates` | 匯率進位模板與規格模板 | 模板的八個 RPC |
| `/admin/announcements` | 公告 | 公告的四個 RPC |

## 用語

畫面上的每個詞都以 [GLOSSARY.md](../GLOSSARY.md) 為準，包含它列出的「不要用」的說法。新增畫面文字前先查那份。

## 測試

- 單元測試用 Vitest。
- 保留並更新：service、路由守衛、純邏輯（約 2,100 行）。
- 新元件只寫少量、以行為為主的測試（例如「加到上限時加號停用」），不檢查畫面結構。
- 端對端用 Playwright，五條流程（`web/e2e/flows/`）與無障礙檢查（`web/e2e/a11y.ts`）。
