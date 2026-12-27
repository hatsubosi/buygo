# 演算法與併發做法

> [領域規則目錄](domain-rules.md) 裡需要步驟的規則，在這裡寫成可以照著實作的做法。
> 虛擬碼不是 Go，只表達順序；實作照現有分層（service 開交易、repository 下 SQL）。
> 這份、[domain-rules.md](domain-rules.md)、[frontend.md](frontend.md)、[decisions.md](decisions.md)、[schema.sql](schema.sql) 加上 `proto/buygo/v1/`（API 契約）就是準則；規則改了，同一個提交裡改這份文件。
> 「交易」指一筆 PostgreSQL 交易，隔離等級用預設的 READ COMMITTED，正確性靠明確的列鎖。
> 「現在」一律從注入的時鐘取（service 建構時傳入 `func() time.Time`），不直接呼叫 `time.Now()`，測試才能固定時間。
> 規則會拿來和「現在」比較的時間欄位，一律由程式用這個時鐘寫入，不靠資料表的 `DEFAULT now()`（資料庫的時間不受測試的時鐘控制）：
> `sessions.created_at`、`last_seen_at`、`expires_at`（A-13 的 90 天上限）、`orders.created_at`（A-18 的 `payment_timing_changed`）、
> `order_items.ordered_at`（OR-04、分配的先後）、`group_buys.payment_timing_changed_at`、`group_buys.archived_at`、`events.archived_at`（A-13b）、`manager_invites.expires_at`、`used_at`、`access_tokens.expires_at`。
> 其中 `sessions.created_at`、`sessions.last_seen_at`、`orders.created_at`、`order_items.ordered_at` 在 [schema.sql](schema.sql) 刻意拿掉了預設值，忘了寫入會直接被 `NOT NULL` 擋下。其他表的 `created_at` 也由程式寫入，預設值只是手動下 SQL 時的保險。
> **凡是寫後端的寫入，都要先讀下面「共通：鎖的順序」與 A-13 的「請求裡的 ID」。**

## 共通：鎖的順序

為了不發生死結，任何一筆交易要鎖多種列時，**一律照這個順序**，同一種列依 ID 由小到大：

1. `group_buys` 或 `events`（需要時才鎖）
1a. `proposers`，再 `proposals`（每種依主鍵由小到大）。**寫這兩張表的交易都先握著團購列**：一般是 `FOR SHARE`；清除（A-13b）、刪除自己（A-13c）、轉成上架商品（A-22）用 `FOR UPDATE`。
2. `group_buy_costs`
3. `product_specs` 或 `event_items`
4. `orders` 或 `registrations`
5. `order_items`
6. `payments`
7. `users`（刪除自己時排在上面幾層之後，A-13c；其他交易寫入指著使用者的列時，外鍵本來就會在最後對它拿 `FOR KEY SHARE`），例外：`AcceptProposal` 在訂單**之前**就依 ID 拿提出者與審核的人兩列 `users` 的 `FOR KEY SHARE`（A-22）；緊接著是同一個人的 `email_changes`（A-20）：`email_changes` 只在握著那個人的 `users` 列時鎖或寫（例外：每日清除用一句 `SKIP LOCKED` 刪過期的列，不等任何鎖）
8. `manager_invites`（A-1c：建立、接受、撤銷邀請，`RemoveManager`，降級的 `SetRole`，刪除自己；其中要碰 `users` 列的建立、接受、降級與刪除自己，都先拿 `users` 列才碰邀請列）
9. `notifications`（A-20）：最後一層。寫了它之後，這筆交易不再拿任何鎖、也不再寫別的表（之後只能做不上鎖的 `SELECT`，例如組回傳值）

不需要某一層就跳過，但不可以倒著拿。

`image_previews`（PV-07）不在這個順序裡：它只由獨立的單句寫入（上傳與 `make-previews` 的 `INSERT … ON CONFLICT (file_id) DO UPDATE`、`make-previews` 的 `DELETE`），不和別的寫入放在同一個交易裡，也不拿順序裡的任何鎖。

`bundles` 的列本身不是一層：只在握著團購列、而且**這項商品的每一個規格列**都 `FOR UPDATE` 時寫入（和別的規格一起依 ID 鎖；鎖住之後多出沒鎖到的規格就回 `CONFLICT`），指定主人時另外握著主人的訂單列。所以開一套與改這項商品、開滿套數的另一個人都排隊；認領只鎖自己要的規格，和同一個子項目的其他認領排隊。`bundles` 指向商品而不是團購，寫它的交易握著訂單鎖也不會回頭拿團購列。結算（A-23）是團購列、那幾項商品的全部規格（一次，依 ID）、主人的訂單（一次，依 ID）、明細。經營者對套組的寫入（A-23）是團購列 `FOR SHARE`、那幾項商品的全部規格、**一次**鎖住它會碰的全部訂單（主人與認領的人）。

順序裡沒有列名的子表，寫入時靠上層的列鎖：`products` 握著團購列（`FOR SHARE` 或 `FOR UPDATE`）時寫，`pickup_options` 在 `UpdateGroupBuy` 握團購列 `FOR UPDATE` 時寫，`event_discounts` 在 `UpdateEvent` 握活動列 `FOR UPDATE` 時寫；`registration_items` 握著報名列時寫（改名額數另外先鎖 `event_items`，規則 1）。`group_buy_managers`、`event_managers` 在移除、從常用名單加入、轉移時握團購或活動列 `FOR UPDATE`，接受邀請時握 `FOR SHARE`；刪除自己（A-13c）直接刪，先動管理員列、再動邀請列。刪除自己時，他的 `user_identities`、`sessions`、`access_tokens` 是握著他的 `users` 列刪的。

`tracking_numbers` 的列本身不上鎖，只在握著擁有者那一列的鎖時寫入：國內的號碼先拿訂單列 `FOR UPDATE`（第 4 層），海外的號碼先拿團購列 `FOR UPDATE`（第 1 層）；上限也在這把鎖底下數（A-19）。

`group_buy_vips` 與 `favorite_vips` 相同：VIP 名單只在握著團購列 `FOR UPDATE`（第 1 層）時寫入，人數在這把鎖底下數（VP-10）；加入時先團購列、再 `users` 列、再常用 VIP 的列。`CreateGroupBuy` 先不上鎖讀出創建者的常用 VIP，把他們和創建者、管理員的 `users` 列依 ID 一次鎖完（已刪除的常用 VIP 略過），再對常用 VIP 的列 `FOR SHARE`，抄進名單的是這次還在的那些。有兩種寫入不拿既有團購列的鎖：`CreateGroupBuy`（寫的是同一筆交易剛建的團購，別人看不到它，VP-12），以及刪除自己（A-13c）：剛好同時把他加進別的團購時，它會刪掉沒鎖住的那個團購的名單列；刪的只是沒有訂單的列，不影響金額。下單、重新計價握團購列 `FOR SHARE`，所以整筆交易裡名單與 VIP 匯率不變（VP-11）。常用 VIP 比照常用管理員：先鎖擁有者的 `users` 列再數。

**第 1 層（團購列）什麼時候要鎖**：凡是「先檢查團購的狀態或有沒有訂單，再寫入」的交易都要鎖，否則檢查和同時進來的下單會互相穿透。下表是這個寫法的例子，不是全部：

| 交易 | 鎖法 | 擋下的情況 |
|---|---|---|
| `SaveMyOrder`、`AdjustOrder` | 交易一開始 `SELECT ... FROM group_buys WHERE id = ? FOR SHARE`，狀態、計價方式等**都用這次讀到的值** | 改回草稿、改計價方式、刪除團購與第一張訂單同時發生 |
| `UpdateMyPickup`、`SetOrderPickup` | 交易一開始對訂單所屬的團購列 `FOR SHARE`，之後才讀 `pickup_options`、再鎖訂單列 | 選取貨方式與「拿掉這種取貨方式」（GB-20）同時發生 |
| `UpdateGroupBuyStatus`、`DeleteGroupBuy` | 交易一開始 `FOR UPDATE` 鎖團購列，之後才查「有沒有訂單」與「有沒有待審核的提出」（改回草稿、刪除，PX-34）；截止、封存與結算（BD-27）、重新開放與收回歸來的（BD-34） | 同上（另一邊）；提出與改回草稿、刪除團購同時發生 |
| `UpdateGroupBuy` | 交易一開始 `FOR UPDATE` 鎖團購列，之後才查 GB-17 的「有沒有明細或待審核的提出」、BD-06 的「有沒有開過套組」、GB-20 的「有沒有訂單選了它」；改了截止時間而重新開放時收回歸來的（BD-34，A-23） | 改計價方式或來源幣別與第一筆明細同時發生；拿掉取貨方式與有人選它同時發生 |
| `ProposeProduct`、`UpdateMyProposal`、`WithdrawMyProposal`、`AcceptProposal`、`RejectProposal` | 交易一開始 `FOR SHARE` 鎖團購列（A-21、A-22） | 改幣別、改計價方式、改回草稿、封存、刪除團購與提出或審核同時發生 |
| `AdvanceBundles`（A-23） | 交易一開始 `FOR SHARE` 鎖團購列；狀態與截止時間用鎖到之後讀到的值 | 和重新開放、改截止時間、封存同時發生 |
| `FailBundle`（A-23） | 依序：團購列 `FOR SHARE` → 那項商品的全部規格（一次、依 ID `FOR UPDATE`）→ 主人與明細在那一套裡的訂單（一次、依 ID **`FOR KEY SHARE`**，不改訂單列）→ 更新明細 → 更新那一套 | 和交付、確認分攤（訂單 `FOR UPDATE`）、推進、認領同時發生 |
| `ChangeBundleOwner`（A-23） | 截止了還沒結算時先另開一筆交易結算。依序：團購列 `FOR SHARE` → 那項商品的全部規格（依 ID `FOR UPDATE`）→ 要開單時 `INSERT` 新主人的訂單（外鍵鎖到他的 `users` 列）→ 新舊主人的訂單（一次、依 ID `FOR UPDATE`）→ 歸來的明細、兩張訂單 → 那一套（`owner_id` 的外鍵鎖 `users`）→ 寄件匣 | 和認領、結算、推進、確認分攤、新主人刪除自己同時發生 |
| `MoveBundleItem`（A-23） | 截止了還沒結算時先另開一筆交易結算。依序：團購列 `FOR SHARE` → 那項商品的全部規格（依 ID `FOR UPDATE`）→ 對方沒有訂單時 `INSERT`（外鍵鎖到他的 `users` 列）→ 原持有人、對方、主人的訂單（一次、依 ID `FOR UPDATE`）→ 明細、原持有人與對方的訂單 → 寄件匣 | 和換主人、推進、重新開放、確認分攤、對方刪除自己同時發生 |
| 結算的定時工作（A-23） | 交易一開始 `FOR SHARE` 鎖團購列，再用這次讀到的狀態與截止時間判斷要不要結算 | 和重新開放、改截止時間同時發生 |
| `ConvertProposedProduct` | 交易一開始 `FOR UPDATE` 鎖團購列（A-22） | 轉換和同時的下單、新增商品、重新計價交錯 |
| `SetGroupBuyVipRate`、`AddGroupBuyVip`、`AddGroupBuyVipsFromFavorites`、`RemoveGroupBuyVip` | 交易一開始 `FOR UPDATE` 鎖團購列 | 名單或 VIP 匯率與同時的下單、重新計價交錯 |
| `DeleteProduct`、`UpdateProduct`（含刪規格） | 團購列 `FOR SHARE`，再依 ID 由小到大 `FOR UPDATE` 鎖住這項商品的**全部**規格列（`lockProduct`），之後才讀、查有沒有明細（PR-05） | 改商品、刪規格與同時的下單 |
| `CreateProduct`、`CreateProducts` | 交易一開始 `FOR SHARE` 鎖團購列，之後才讀團購 | 新增商品與改設定、改狀態同時發生 |
| `RepriceOrders` | 團購列 `FOR SHARE` → 全部規格 → 全部訂單（各依 ID `FOR UPDATE`） | 重新計價與改設定、下單同時發生 |
| `AdvanceStatus`、`FailSpecItems` | 寫入時團購列 `FOR SHARE`，再 `FOR UPDATE` 鎖規格列，再依 ID `FOR KEY SHARE` 鎖這些規格在來源狀態有明細的訂單列（A-7） | 移動明細與改設定、下單同時發生 |
| `FailOrderItem`、`MarkOrderDelivered`、`CancelOrder` | 團購列 `FOR SHARE` → 規格列 `FOR UPDATE` → 訂單列（`FailOrderItem` 是 `FOR KEY SHARE`，另外兩個 `FOR UPDATE`） | 明細的寫入與改設定、下單同時發生 |
| 費用的寫入（建立、修改、刪除、確認與取消確認分攤） | 團購列 `FOR SHARE`（`group_buy_costs` 的列在建立以外另外 `FOR UPDATE`） | 費用與改設定同時發生 |
| `TransferGroupBuy`、`CreateManagerInvite`、`RemoveManager`、`AddManagersFromFavorites`、`SetGroupBuyDiscordWebhook` | 交易一開始 `FOR UPDATE` 鎖團購列，之後才檢查 | 轉移、管理員與設定的寫入互相同時發生 |
| `AcceptManagerInvite` | 團購列 `FOR SHARE`，之後才鎖 `users` 列與邀請列 | 接受邀請與移除管理員、轉移同時發生 |
| 封存清除（A-13b） | 交易一開始 `FOR UPDATE` 鎖團購列（條件帶 `archived_at`），再鎖訂單列 | 清除與還原同時發生 |
| 截止的掃描（NT-28） | `FOR NO KEY UPDATE SKIP LOCKED` 鎖團購列，條件在鎖的那一句裡 | 掃描與改截止時間、另一個實例的掃描同時發生 |

`FOR SHARE` 互相不擋，所以很多人同時下單不會因為這把鎖排隊；只有改設定、改狀態、刪除時才會等。
在 READ COMMITTED 下，等到鎖之後讀到的是對方提交後的最新值，所以「鎖住再讀」就夠了，不必重讀。
萬一還是撞到外鍵（PostgreSQL 錯誤碼 `23503`，例如團購或規格在別的路徑被刪），一律轉成 `FailedPrecondition`，不要變成 `Internal`。

**三條一定要遵守的規則**（設計複查時發現少了它們會出錯）：

1. **任何會新增、修改、刪除 `order_items` 的交易，都要先用 `FOR UPDATE` 鎖住它會碰到的規格列**（依規格 ID 由小到大）。
   開一套（`SaveMyOrder` 的 `open_bundles`）與取消一套另外鎖那項商品的全部規格。
   這包含：結算（A-23）、重新開放的收回（A-23，刪明細）、SaveMyOrder、AdjustOrder、AdvanceStatus、AdvanceBundles、FailBundle、ChangeBundleOwner、MoveBundleItem、FailSpecItems、FailOrderItem、MarkOrderDelivered、CancelOrder、RepriceOrders。
   改規格的數量上限（UpdateProduct）也要先鎖那一列。這樣同一個規格上的所有寫入都是排隊的，不會互相看到過期的資料，也不會死結。
   活動相同：任何會動 `registration_items` 的**名額數或列的增減**的交易先鎖它碰到的 `event_items` 列；改項目的上限也是。
   例外：`AcceptProposal` 的規格是同一筆交易剛建的，提交之前別人看不到，不用鎖，也不會有人等它。
   活動的例外：`SetAttendance` 只改已到名額數、不影響名額的合計，所以只鎖報名列（A-14b），不鎖 `event_items`。
2. **每一個 UPDATE 與 DELETE 都要帶上「我以為它是什麼狀態」的條件，並檢查實際影響的列數。**
   例如刪除未下單的明細要寫 `WHERE id = ? AND status = 'unordered'`；影響 0 列代表資料已被別人改過，整筆交易回滾並回報衝突。
   付款紀錄相同：成員改或刪要帶 `status = 'pending'`。
3. **「沒有就建立」一律用 `INSERT ... ON CONFLICT DO NOTHING`，再 `SELECT ... FOR UPDATE`。**
   不可以先 INSERT、撞到唯一鍵再重讀：PostgreSQL 在唯一鍵衝突後整筆交易已經作廢，後面的指令都會失敗。

鎖住規格列之後才讀明細（讀到的才是最新的）；不要在鎖之前先讀明細再拿來用。

## A-1 狀態與「實際開放中」

```
effective_status(gb, now):
  if gb.status == open and gb.deadline != null and now >= gb.deadline: return closed
  return gb.status
```

- 回應裡同時給 `status`（存的值）與 `effective_status`；前端只看後者。
- 允許的轉換（活動相同）：

| 從 | 到 | 誰 | 條件 |
|---|---|---|---|
| 草稿 | 開放中 | 創建者、管理員 | 至少一種取貨方式（團購）、至少一種付款方式、至少一項上架商品（團購開了「開放成員提出商品」時可以沒有）或活動項目；截止時間為空或在未來（可在同一個請求裡改） |
| 開放中 | 已截止 | 創建者、管理員 | 無 |
| 已截止 | 開放中 | 創建者、管理員 | 截止時間為空或在未來（可在同一個請求裡改） |
| 開放中、已截止 | 草稿 | 創建者、管理員 | 沒有任何訂單或報名；團購也沒有待審核的提出（PX-34） |
| 草稿、開放中、已截止 | 已封存 | 創建者 | 無 |
| 已封存 | 已截止 | 創建者 | 無 |

- 改成已封存時記下 `archived_at = now`，離開已封存時清成空值；資料表用 CHECK 保證「狀態是已封存」和「有封存時間」同時成立。這個時間只給 A-13b 用，不在契約裡。
- 表中「創建者」都包含系統管理員。其他轉換一律拒絕（`FailedPrecondition`）。
- 已封存的團購不能改設定與商品：`UpdateGroupBuy`、`AddProduct`、`UpdateProduct`、`DeleteProduct`、`BatchAddProducts` 一律 `FailedPrecondition`
  （沒有 reason，訊息寫「團購已封存，請先還原成已截止」）。要改就先用上表最後一列還原。讀取不受影響；其他動作照各自的規則。
- `UpdateGroupBuyStatus` 從草稿改成開放中時，GB-15、GB-16 的「至少一種」與「至少一項上架商品或開了代購」在鎖住團購列之後檢查（`proposals_open`，PX-01；代購商品不算上架商品，PX-18）；從已截止改回開放中時不檢查這幾項。活動相同。
- 套組（團購）：改成已截止、已封存時在同一筆交易裡結算（BD-27）；改回開放中時收回已結算、還沒下單的套組歸給主人的部分（BD-34）。步驟在 A-23。
- 存的狀態是「開放中」但截止時間已過時，視為從「已截止」出發來判斷。此時要求改成「已截止」是允許的：把存的狀態改成已截止（結果不變，但之後改截止時間不會意外重新開放）。
- 改設定（UpdateGroupBuy、UpdateEvent）時，若新的截止時間會讓實際狀態從已截止變回開放中，拒絕，並提示要用改狀態的動作重新開放。
- **計價方式與來源幣別在團購已有任何訂單明細或待審核的提出、或開過任何一套套組後不能改**（GB-17、PX-34、BD-06）。原因：整單結算的明細沒有定住的單價，改成逐項定價後金額會變成 0。
- `UpdateGroupBuy` 在鎖住團購列之後，依這個順序檢查，回第一個不符的（1 到 7 都是 `FailedPrecondition`、沒有 reason，訊息直接顯示給主辦人）：
  1. 已封存 → 拒絕（上面那一條）。
  2. GB-18：存的狀態是開放中、實際已截止，而新的截止時間為空或在未來 → 拒絕。
     這一項之後、下一項之前檢查封面圖片的鍵（A-16b；不符回的是那一節寫的錯誤，不是 `FailedPrecondition`）。
  3. GB-17、BD-06、PX-34：已有明細、開過套組、或有待審核的提出（依此順序），而計價方式或來源幣別變了 → 拒絕。
  4. VP-09：團購設了 VIP 匯率而來源幣別變了 → 拒絕，訊息「請先清掉 VIP 匯率」。排在 GB-17 之後：已經有人下單時，清掉匯率也改不了幣別。
  5. PR-12：新的計價方式是整單結算、原本不是，而這個團購有任何商品的 `exchange_rate` 或 `rounding_method` 非空 →
     拒絕，訊息「這些商品有自己的匯率或進位，請先到商品頁清掉：」加上商品名稱（依商品的排序，用「、」分隔，最多列 10 個，超過寫「等 N 項」）。
  6. GB-20：舊的取貨方式裡有、新的 `pickup_options` 裡沒有的每一種 `type`，查 `SELECT count(*) FROM orders WHERE group_buy_id = ? AND pickup_type = ?`；
     任何一種大於 0 → 拒絕，訊息「有 N 張訂單選了〇〇，不能拿掉」（〇〇是自取、宅配、店到店；有兩種以上時每種一句）。只改運費、收件資料怎麼收、備註、連結不算拿掉。
  7. GB-21：存的狀態不是草稿，而新的設定沒有任何取貨方式，或現金與轉帳都沒開 → 拒絕，訊息「團購已經開放過，取貨方式與付款方式都至少要留一種」。
     活動的 `UpdateEvent` 照同樣的寫法檢查付款方式那一半（EV-02）。
  8. 重算價格之後：商品價格或 VIP 價超過 `money.MaxAmount` → `InvalidArgument`；有費用的幣別不是 TWD 也不是新的來源幣別 → `FailedPrecondition`；費用以新匯率換成台幣超過 `money.MaxAmount` → `InvalidArgument`。
  每一條各有規則測試；拒絕時資料完全不變（同一筆交易回滾）。
- 代購設定（PX-01）：`GroupBuySettings.proxy` 是唯一一個「沒帶就不動」的欄位；`UpdateGroupBuy` 沒帶時原樣保留，`CreateGroupBuy` 沒帶時是關、20。它跟其他設定在同一個 `UPDATE` 裡寫入。所有讀得到團購的人都拿得到，不遮。
- 取貨方式的備註（PK-08）：`note` 去掉前後空白後存；空字串存 NULL；超過 30 字（以字元計，OR-18）→ `InvalidArgument`。純文字，前端照「外部內容」顯示。

### A-1b 讀團購與活動時要遮掉的設定（GB-19）

`GetGroupBuy`、`ListGroupBuys`、`GetEvent`、`ListEvents` 是公開的（`Access: Public`，登入與否都能呼叫，有 session 或存取權杖就認出是誰），回應裡的設定要依呼叫者遮掉：

| 欄位 | 誰拿得到 |
|---|---|
| `actual_exchange_rate`（實際結匯匯率） | 只有經營者與系統管理員；其他人拿到空字串 |
| `payment.transfer_instructions`（轉帳說明） | 經營者、系統管理員，以及在這個團購有訂單（活動：有報名）的人；其他人拿到空字串 |
| `pickup_options[].external_url`（超商系統的共用連結） | 同上 |
| `organizer_contacts`（主辦人聯絡方式，GB-23、EV-05） | 經營者與系統管理員；在這個團購有訂單（活動：有報名）的人；可見度是「所有人」時，任何讀得到這個團購或活動的人。其他人整個欄位都不帶（連可見度也不帶） |
| `managers`、`invites`、`order_count`、`registration_count` | 只有經營者與系統管理員 |
| `discord_enabled`、`discord_webhook_set`、`discord_webhook_failed`（頻道設定的狀態，NT-25） | 只有經營者與系統管理員，而且網站開了頻道通知；webhook 網址本身不給任何人 |

列表（`ListGroupBuys`、`ListEvents`）一律不帶前三項，也一律不帶主辦人聯絡方式（可見度是「所有人」也一樣）。現金與轉帳各自有沒有開、取貨方式與運費仍然公開。

`invites` 回傳哪些邀請：沒有撤銷，而且（還沒過期，或已經被用過）的全部邀請，依建立時間新到舊。
也就是說：還能用的、已經用過的（畫面顯示是誰用的）會出現；撤銷的、過期而沒人用的不出現。過期超過 30 天的會被定期清除（A-13），清掉之後也不出現。
**VIP（VP-08）**：`vip_exchange_rate` 與商品、規格的 `vip_price_final` 只給經營者、系統管理員，以及呼叫者自己在這個團購的 VIP 名單上時；列表一律清掉 VIP 匯率（經營者的列表除外）。`viewer_is_vip` 只由 `GetGroupBuy` 回，呼叫者在名單上**而且**團購有 VIP 匯率才是 true；經營者不在名單上是 false，畫面據此決定顯示哪個價格。

**代購商品（PX-18）**：repository 載入的團購永遠含全部商品（整單結算的金額要找代購商品的原始價格），過濾只在組回應時做：`GetGroupBuy` 的 `products` 是上架商品（`proposed_by` 是空的），`proposed_products` 是呼叫者看得到的代購商品（經營者全部、提出者自己的）；`product_count` 與首頁主打的 `item_count` 只數上架商品。`proposer` 只給經營者。商品的順序是上架商品（`sort_order`、id）在前，代購商品依 `created_at`、id；新的上架商品的 `sort_order` 是上架商品的最大值加 1（PX-23）。

成員要看轉帳說明時已經有訂單了（回報付款的畫面），所以不影響流程。遮欄位的邏輯寫成一個函式，四個 RPC 都呼叫它。

**誰看得到（GB-25、EV-07，開發者 2026-12-19 決定）**：團購與活動各有 `visibility`（`everyone` 或 `signed_in`，資料表的 `visibility` 欄，預設與既有的列都是 `everyone`）。四個 RPC 仍是公開的；規則在 service 裡逐個團購、活動判斷，不靠登入的攔截器。

```
GetGroupBuy / GetEvent(id)
  1. 讀不到這一列                       → NotFound
  2. 這個呼叫者讀不讀得到（GB-05、GB-06、EV-01：草稿只有經營者與系統管理員；
     已封存還有在裡面有訂單或報名的人；開放中與已截止所有人）
     讀不到                            → NotFound
  3. visibility = signed_in 而呼叫者沒登入 → Unauthenticated，不帶任何內容
  4. 其他                              → 照 GB-19 遮欄位後回傳
```
第 3 步排在第 2 步後面，所以訪客對草稿與已封存的 `signed_in` 團購仍是 `NotFound`：這個新的答案不會透露草稿或已封存的存在。「登入」指 session 或存取權杖認得出一位沒停權的使用者（停權的人在更前面的攔截器就被拒絕）；登入的人（任何角色）在第 3 步都過。已經下單或報名的人讀得到的和以前一樣。
`ListGroupBuys`、`ListEvents`、`GetHomeFeatured` 一律只含 `everyone`（A-15、HM-04），對任何呼叫者都一樣；`ListManager*`、`ListAll*`、`GetMyOrders`、`GetMyTodos`、邀請的預覽不看這個設定。公開的 RPC 只有 `GetGroupBuy`、`ListGroupBuys`、`GetEvent`、`ListEvents`、`GetHomeFeatured`、`GetMe`、`ListAnnouncements`、`TurnOffNotifications` 八個，後三個不帶團購或活動的資料；其他 RPC 都要登入，所以訪客不會從別處看到 `signed_in` 的團購。
**不在這個設定範圍內：圖片的網址**（封面與商品圖，含一段隨機的 ID）沒登入也打得開；知道網址的人看得到圖，但團購本身（名稱、商品、價格）看不到。已知，接受。
改設定：`CreateGroupBuy`、`UpdateGroupBuy`、`CreateEvent`、`UpdateEvent` 帶 `visibility`，沒給當 `everyone`，不認得的值 `InvalidArgument`；權限與 AZ-01 照舊。它跟其他設定在同一個 `UPDATE` 裡寫入，所以鎖不變：`UpdateGroupBuy` 與 `UpdateEvent` 一開始對團購（活動）列 `FOR UPDATE`（第 1 層），建立只是新增；沒有新增任何鎖。

封存後（GB-06，開發者 2026-12-14 決定）：有訂單或報名的本人仍然讀得到，拿到的欄位同上表；訂單與報名的內容，成員不能再改（改訂單、取消訂單、改取貨方式、改報名都拒絕），經營者也不能調整訂單明細（AJ-06）、推進或標失敗、出貨、重新計價，活動的管理員不能替人報名、修改或移除報名（RG-20）。經營者仍可改取貨方式與加減項；付款仍然可以回報（A-6b）。
成員的訂單頁與活動頁這時不顯示催促的提示（選取貨方式、填超商系統、付款、收款時機改了），也沒有改取貨方式的按鈕；金額、付款紀錄與回報付款的按鈕照常。草稿沒有這個例外。

### A-1c 邀請連結

有「用邀請碼預覽」的 RPC：`GetManagerInvite`。2026-12-08 起這樣做，改掉 2026-11-16 的決定（當時不預覽，接受之前拿不到名稱）：被邀請的人要先知道是哪個團購或活動、誰邀的，才決定接不接受。

- 要登入（`/invite/:token` 的路由守衛會把訪客帶去登入再回來）；存取權杖也可以呼叫。
- 回傳邀請是給團購還是活動（`kind`）、那個團購或活動的名稱（還沒有名稱時是空字串）、邀請人（顯示名稱與頭像；邀請頁只顯示名稱）。不回傳邀請的期限或其他管理員。
- 空的、不存在、已撤銷、已過期、已用過的邀請碼一律回同一個 `NotFound`，不透露是哪一種；邀請頁看到它就顯示「這個邀請連結已經失效」，沒有「接受」鈕。
- 只讀，不消耗邀請。`AcceptManagerInvite` 一呼叫就把邀請用掉，前端只能在使用者按下「接受」之後呼叫它，不可以在進頁面時先呼叫。接受時同一個邀請失效仍回 `FailedPrecondition`（`INVITE_UNUSABLE`），邀請頁也當成失效處理。

```
CreateManagerInvite：明文 = NewSecret()（A-13），只存雜湊；expires_at 預設 7 天後、最長 30 天；明文只回傳這一次
AcceptManagerInvite(明文)：
   交易開始
   鎖邀請所屬的團購或活動列（FOR SHARE），再鎖呼叫者的 users 列（lockLiveUser）；已刪除 → NotFound
   invite = SELECT ... WHERE token_hash = ? FOR UPDATE；找不到 → NotFound
   已撤銷、已過期、used_at 非空 → 拒絕（FailedPrecondition，INVITE_UNUSABLE）
   呼叫者已經是這個團購或活動的創建者或管理員 → 不做事、不消耗邀請，直接回傳它的 ID
   否則 → 加進管理員；invite.used_at = now、invite.used_by = 呼叫者
   交易結束
```

一個連結只能讓一個人成為管理員。要邀兩個人就產生兩個連結。

做邀請的人不再經營這個團購或活動時（GB-24），他為它做的、還沒用也還沒撤銷的邀請在同一筆交易裡設 `revoked_at = now`：`RemoveManager`（創建者或系統管理員移除他，或他自己退出）與刪除自己（A-13c，所有的邀請）。之後它和任何已撤銷的邀請一樣：預覽 `NotFound`，接受 `INVITE_UNUSABLE`，清單不列。轉移（GB-11）不撤銷，原創建者留下當管理員；停權也不撤銷。
系統管理員的角色被改成別的時（`UpdateUserRole`，AU-09 的檢查照舊先過），`SetRole` 在同一筆交易裡，把他做的、`used_at` 與 `revoked_at` 都是空的邀請設 `revoked_at = now`，但不動他創建或管理的那個團購或活動的邀請（GB-09 讓創建者與系統管理員做邀請：系統管理員同時是某個團購或活動的管理員時，可以用系統管理員的身分為它做邀請，降級之後他仍在經營它，這些邀請和創建者的一樣留著）。升級、非系統管理員之間換角色、沒有真的降級都不撤銷。
鎖：`change` 先依 ID 由小到大鎖操作者與對象的 `users` 列（`FOR UPDATE`，這是原本就有的），撤銷的 `UPDATE` 再拿到邀請列；`AcceptManagerInvite` 照 A-1c 的順序先鎖團購或活動列（`FOR SHARE`），再鎖接受者的 `users` 列（`lockLiveUser`），最後鎖邀請列（`FOR UPDATE`）。兩邊都是先 `users` 列再邀請列（「共通：鎖的順序」第 7、8 層），所以只會一邊等另一邊，不會死結：接受的人是操作者或對象時在 `users` 列上等，其他人在邀請列上等。接受先到，邀請就已經被用掉，撤銷的 `UPDATE` 看見 `used_at` 不是空而略過；撤銷先到，接受等到之後重讀，看見 `revoked_at` 就回 `INVITE_UNUSABLE`。這些交易（`change`、接受、建立邀請、`RemoveManager`）萬一仍收到資料庫的死結或序列化失敗，和其他寫入一樣轉成 `Aborted`（A-17），可以重試。
`CreateManagerInvite` 寫入邀請前先對做邀請的人的 `users` 列呼叫 `lockLiveUser`（A-13c），所以刪除自己的交易之後不會冒出沒被撤銷的新邀請；鎖完之後，再讀一次做邀請的人現在是不是系統管理員或這個團購、活動的創建者，都不是就回 `PermissionDenied`，所以降級提交之後，帶著舊角色的請求也不會留下沒被撤銷的新邀請。

### A-1d 常用管理員（FM-01 到 FM-04）

```
AddFavoriteManager(user_id)：
   user_id 是呼叫者自己 → InvalidArgument
   先 SELECT 呼叫者自己的 users 列 FOR NO KEY UPDATE（讓同一個人的兩個請求排隊，50 人的上限才不會被同時送出的請求超過）
   user_id 目前不是「creator_id 是呼叫者」的任何一個團購或活動的管理員 → NotFound
       （只看 creator_id；系統管理員不適用 GB-12，他只能加自己創建的團購或活動的管理員）
       （查 group_buy_managers 與 event_managers 兩張表）
   名單已有 50 人而這個人不在裡面 → FailedPrecondition（沒有 reason，訊息寫「常用管理員最多 50 位」）
   INSERT ... ON CONFLICT DO NOTHING
AddManagersFromFavorites(group_buy_id, user_ids)：        # 活動版相同
   載入團購並確認呼叫者是創建者或系統管理員（AZ-01、GB-09）
   user_ids 是空的或超過 50 個 → InvalidArgument
   任何一個 user_id 不在「呼叫者自己的」favorite_managers 裡 → NotFound，整個不做
   其餘的 INSERT INTO group_buy_managers ... ON CONFLICT DO NOTHING；user_id 是創建者的略過；user_ids 裡重複的 ID 當成一個
   不看團購或活動的狀態（草稿到已封存都能加），也不看對方是否被停權
   INSERT 撞到外鍵（團購或使用者剛好被刪）→ 回 NotFound，不要變成 Internal
RemoveManager(group_buy_id, user_id)：                    # 活動版相同
   呼叫者看不到這個團購（例如別人的草稿）→ NotFound；看得到但不是創建者、管理員或系統管理員 → PermissionDenied（AZ-01）
   呼叫者是創建者或系統管理員 → 可以移除任何管理員
   呼叫者是管理員而且 user_id 是自己 → 可以（FM-04）；不動任何人的常用管理員名單
   呼叫者是管理員而 user_id 是別人 → PermissionDenied
   權限通過後，user_id 不是這個團購的管理員（包含是創建者本人）→ NotFound
   刪掉管理員列之後，同一筆交易裡撤銷 user_id 為這個團購做的、還沒用也還沒撤銷的邀請（GB-24；團購列已被 FOR UPDATE 鎖住）
```

系統管理員代創建者操作時，用的是系統管理員**自己的**名單，不是創建者的。
名單只是方便勾選的清單，不代表任何權限；被加入常用名單不通知。真的被加為管理員的人收到一封信（同一筆交易最後寫寄件匣，NT-22；本來就是管理員或創建者的不記），下次開「我經營的」也會看到那個團購或活動，不想管可以自己退出。

常用 VIP（VP-10）照同一套：鎖住擁有者的 `users` 列再數再加，最多 50 人；讀、加、移除都要先是經營者（`PermissionDenied`）；加入團購時只能加自己名單上的（`AddGroupBuyVipsFromFavorites`），整批在團購列的鎖裡做。

### A-1e 商品的規格：預設規格與以 ID 比對（PR-01、PR-05、PR-06、PR-07）

「預設規格」= 名稱是空字串的規格（`is_default = true`，資料表有 `CHECK ((name = '') = is_default)`）。沒有變體的商品恰好有一個，而且只有它一個。
畫面上不顯示它的名稱，也不顯示規格的選擇（只顯示商品本身與數量加減）；數量上限、每人限購、規格圖片都設在它上面。

```
先檢查請求的 specs（AddProduct、UpdateProduct、BatchAddProducts 都一樣）：
   名稱去掉前後空白後比較；有兩個以上規格而其中任何一個名稱是空的 → InvalidArgument（「有多個規格時每個都要有名稱」）
   名稱重複 → InvalidArgument
   套組（帶 bundle 設定，BD-01）：子項目 1–100 個，每個都要有名稱、自己的原始價格、每套幾個，不能設數量上限；
      Σ 子項目原始價格 × 每套幾個 要等於商品的原始價格（十進位數比，BD-02）
   UpdateProduct 帶不帶 bundle 要和商品原本的種類一致（BD-03）；BatchAddProducts 不收 bundle（PR-08）

AddProduct / BatchAddProducts：
   specs 是空的       → 建立一個預設規格：name = ''、沒有上限、沒有限購
   specs 只有一個、名稱是空的 → 照它建立預設規格（帶它的 max_quantity、per_person_limit、圖片、來源連結）
   否則                → 照清單建立具名的規格（is_default = false）

UpdateProduct(product_id, product, specs)：
   current = 這項商品現在的規格（先依 ID 由小到大 FOR UPDATE 鎖住，見開頭的「第 1 層」那張表與規則 1）
   specs 是空的：
      current 只有預設規格 → 規格整個不動（ID、上限、限購都保留），只更新商品本身的欄位
      current 是具名的規格 → InvalidArgument（「要改成沒有變體，請送一個名稱為空的規格」）
   specs 裡名稱是空的那一個（這時它一定是唯一的一個）：
      id 是空的、current 有預設規格 → 視為那個預設規格（用它的 ID 更新），不新建
      id 非空 → 必須是這項商品的規格（AZ-01）；照一般的「有 ID 的更新」
   其他照 PR-06：有 ID 的更新（必須屬於這項商品，否則 NotFound）、沒 ID 的新增、current 裡沒出現的刪除（有明細參照就整個拒絕，PR-05）。套組開過任何一套之後，子項目 ID 與每套幾個要和現在的一樣（BD-04），最多幾套不能低於沒失敗的套數（BD-05）；這時所有規格列都已 `FOR UPDATE`（鎖住之後重讀，多出沒鎖到的規格就回 `CONFLICT`，所以走到這裡的寫入一定鎖住了它看到的每一列；`DeleteProduct` 相同），開套的人拿不到
   規格名稱從空改成非空（或反過來）時，is_default 跟著改；同一個規格 ID 不變，已下的訂單不受影響
   改 max_quantity 照 PR-07：不能比該規格目前非失敗的已訂數量少
```

用戶端的做法：讀 `GetGroupBuy` 拿到每個規格的 `id`，更新時**一律把既有規格的 `id` 帶回去**（包含預設規格）。
沒有變體的商品，編輯畫面不顯示規格清單，只顯示「數量上限」「每人限購」兩欄，送出時帶一個 `SpecInput{id: 預設規格的 id, name: ""}` 加上這兩個值。

## A-2 價格換算

輸入：原始價格（十進位，最多兩位小數）、匯率（十進位，最多六位小數）、進位方式、進位位數 `d`（0 到 4；0 = 個位、1 = 十位、2 = 百位）。

**十進位字串的解析**（proto 裡的價格、匯率、費用金額都是字串）：寫成一個共用的函式（放在 `domain`，例如 `ParseDecimal(s, 最多幾位小數, 整數最多幾位)`），
團購的匯率、商品的價格與覆寫的匯率、模板的匯率、費用金額都呼叫它，不要各寫一份。

| 欄位 | 格式（正規表示式） | 其他 |
|---|---|---|
| 原始價格 `price_original`、費用金額 | `^[0-9]{1,10}(\.[0-9]{1,2})?$` | 對應 `numeric(12,2)`；價格可以是 0，費用要大於 0 |
| 匯率（報價、實際結匯、商品覆寫、模板） | `^[0-9]{1,6}(\.[0-9]{1,6})?$` | 對應 `numeric(12,6)`；必須大於 0 |

- 不合格式一律 `InvalidArgument`，訊息指出是哪個欄位。**不可以四捨五入**超過位數的輸入（`numeric` 寫入時會默默進位，所以要在程式裡先擋）。
  被擋的例子：`"1458.123"`、`"-1"`、`"1,458"`、`" 1458 "`、`"1e3"`、`"+5"`、`".5"`、`"5."`、`"0x10"`、全形數字。
- 選填的欄位（實際結匯匯率、商品覆寫的匯率）空字串代表「沒有」，存 NULL；必填的欄位空字串是 `InvalidArgument`。
- 來源幣別 `source_currency`（團購與模板）：必須是三個大寫英文字母（`^[A-Z]{3}$`，ISO 4217 的寫法），可以是 `TWD`；不合就 `InvalidArgument`，不自動轉大寫。資料表也有同樣的 CHECK。
- **金額上限**（2026-12-09 決定）：每一筆台幣金額的絕對值最多 1,000,000,000 元（`money.MaxAmount`）。適用於換算後的價格（新增、修改、批次新增商品，以及改匯率或進位時重算的每一個商品；超過就整筆拒絕，不重算）、取貨運費、會員與管理員的付款金額、加減項，之後的費用與整單結算的單價也照這條。超過一律 `InvalidArgument`。
  單價有上限還不夠：價格乘上數量也要有界，所以另外有兩條（2026-12-18 決定）：一張訂單或一張報名的一個項目最多 100,000 個（`groupbuy.MaxLineQuantity`、`event.MaxItemQuantity`，OR-20、RG-16），
  一張訂單的商品金額加代購費（`goods + proxy_fee`，A-5）、一張報名的合計也最多 `money.MaxAmount`（OR-21、RG-17）；訂單在這次寫入有新增明細時檢查；成為一套的主人（開套、指定或換主人）時沒有新增明細也檢查，用 BD-14 的最壞情況。檢查通過的當下，一張訂單的商品金額加代購費、一張報名的合計都不超過 10 億；之後的改價可能讓訂單超過（見下）。
  這些檢查在儲存的交易裡、成員自己存與管理員代為調整共用同一段程式（`applyWants`、`applySeats`），不另外加鎖。
  已經存在的訂單不重新檢查：重新計價（A-10）、改匯率或進位、改商品價格都不看這個上限，所以這些動作之後訂單可能超過；超過的訂單只能被縮小，不能再增加明細。

```
raw   = price_original * rate          # 十進位乘法，不可轉成 float
unit  = 10^d
q     = raw / unit                     # 十進位
floor: n = floor(q)
ceil:  n = ceil(q)
round: n = floor(q + 0.5)              # 四捨五入，.5 進位（金額不會是負數）
price_final = n * unit                 # bigint
vip_price_final = 同上，rate 換成團購的 vip_exchange_rate；沒設或商品覆寫了匯率 → NULL（VP-01）
```

- 用十進位函式庫（建議 `github.com/shopspring/decimal`；加入前先確認它的現況與授權）。資料庫欄位是 `numeric`，GORM 欄位型別用同一個十進位型別。
- 必測的數字（現有浮點實作會算錯）：`100 × 0.29` 無條件捨去 = 29；`100 × 0.07` 無條件進位 = 7；`100 × 0.57` 無條件捨去 = 57；`50 × 0.14` 無條件進位 = 7。
- 另測：`1458 × 0.26`，無條件進位到十位 = 380；四捨五入到十位 = 380；無條件捨去到十位 = 370。
- VIP 價用**商品的有效進位**；每個寫 `price_final` 的地方都一起寫 `vip_price_final`（VP-02），上限檢查兩個價格都看。
- **代購費（PX-24、PX-25）**：代購商品（`proposed_by` 非 NULL）的每個規格，`proxy_fee_final` = `fee(price_final)`、`vip_proxy_fee_final` = `fee(vip_price_final)`（沒有 VIP 價就是 NULL）；上架商品一律 0 與 NULL，整單結算的團購也一律 0 與 NULL（PX-27）。
  `fee(twd)`：不收 → 0；固定 → 設定的金額；百分比 → 把 `twd × percent / 100` 依**團購的**進位設定進位（百分比以十進位位移除以 100，不經浮點）。寫 `price_final` 的地方一起寫這兩欄。
- 商品的有效匯率 = 商品覆寫值，沒有就用團購的報價匯率。
- 商品的有效進位 = 商品覆寫值，沒有就用團購的。進位方式與進位位數**要嘛兩個都覆寫、要嘛都不覆寫**（資料表有檢查），匯率的覆寫與進位的覆寫互相獨立。
- 團購的報價匯率或進位改變時，在同一筆交易內用各自的有效值重算**該團購所有商品**的 `price_final`（兩者都覆寫的商品算出來不變，不必特別排除）。
- **規格的價格（PR-13）**：規格的有效原始價格 = 規格的 `price_original`，沒有就用商品的；規格的 `price_final` = 有效原始價格以**商品的**有效匯率與進位換算。
  建立、更新商品與上面那條重算時，每個規格的 `price_final` 一起算（沒自訂的規格會等於商品的 `price_final`）。預設規格的 `price_original` 必須是空的，給了就 `InvalidArgument`；規格的價格照「十進位字串的解析」，空字串 = 沿用商品的。
  畫面上的商品列：所有規格的 `price_final` 相同時顯示那個價格，不同時顯示最低的並加「起」。

## A-3 儲存我的訂單（SaveMyOrder）

請求：`group_buy_id`、`items`（proto 的 `repeated DesiredQuantity`，每一項是 `spec_id` 與 `quantity`）、聯絡方式、備註、（選填）取貨方式與欄位、`notice_agreed`。

下面的虛擬碼把一項 `DesiredQuantity` 寫成 `want`（`want.spec_id`、`want.quantity`）。`want.quantity` 的意思是：這位使用者在這個規格上想要的**非失敗總數量**，包含已經下單完成之後的部分。請求裡沒列到的規格視為維持不變。

```
交易開始
  gb = SELECT ... FROM group_buys WHERE id = ? FOR SHARE（開頭「第 1 層」那張表；之後的判斷都用這次讀到的值）
  呼叫者看不到它（草稿、已封存而不是經營者）→ NotFound；effective_status 不是 open → 拒絕（NOT_OPEN。管理員走 AdjustOrder，不走這裡）
  聯絡方式每次都必填（整份取代原本的）；沒帶 → 拒絕
  請求裡同一個 spec_id 出現兩次 → 拒絕；want.quantity < 0 → 拒絕
  open_bundles：最多 10 套、ID 不重複、每套至少認領 1 個、裡面的子項目不帶 bundle_id；子項目併進 items（bundle_id = 新那一套的 ID）
  套組的子項目以（spec_id, bundle_id）算重複，不只 spec_id
  依 spec_id 由小到大 SELECT ... FOR UPDATE 鎖住請求裡的規格，加上每個 open_bundles 商品的全部規格（一次鎖完）（順便驗證它們屬於這個團購，而且是上架商品的，
     或訂單主人自己的代購商品的；別人的代購規格由 WHERE 濾掉，不鎖，回的和不存在的 ID 一樣是 NotFound，PX-20）
  INSERT INTO orders ... ON CONFLICT (group_buy_id, user_id) DO NOTHING      # 帶聯絡方式；已存在就不做事
  order = SELECT ... FROM orders WHERE group_buy_id = ? AND user_id = ? FOR UPDATE
  is_new = 這次 INSERT 有實際插入一列
  is_new 而請求裡沒有任何數量大於 0 的規格 → 拒絕（InvalidArgument，沒有東西可訂），整筆回滾，不留下空的訂單
  gb.notice_text 非空、order.notice_agreed_at 為空（第一次，或這張是管理員代建的）：
     請求沒帶同意 → 拒絕（NOTICE_REQUIRED）；有帶就記 notice_agreed_at = now
  gb.pickup_timing == at_order、order.pickup_type 為空而請求沒帶取貨方式 → 拒絕（PICKUP_REQUIRED）
  對每一套要開的（依 ID 由小到大，兩個請求帶同樣的 ID 才不會互等）：
     商品不是套組 → InvalidArgument；ID 已存在：是本人的、同一項商品 → 是重送，不再開；這一套活著而開套列的子項目與數量（不看順序與 0）和本人現在認領的不同 → CONFLICT、什麼都不寫。其他情形的 ID → CONFLICT（BD-10）
     只有經營者能開 → FailedPrecondition；沒失敗的套數 >= 最多幾套 → BUNDLE_LIMIT（BD-11）
     INSERT bundles（number = 這項商品最大的 + 1、self_opened）ON CONFLICT (id) DO NOTHING，沒插入 → CONFLICT
  對每個 want（spec = want.spec_id 那個規格）：
     spec 是套組子項目而沒帶 bundle_id，或一般規格帶了 → InvalidArgument（BD-15）
     帶 bundle_id：只在這個規格的商品裡找，找不到 → NotFound；
        mine = 這張訂單在（spec, 那一套）的非失敗、非歸來明細；want.quantity == Σ mine → 跳過
        那一套失敗 → 拒絕；已結算 → BUNDLE_SETTLED；AdjustOrder 而團購沒有開放 → NOT_OPEN
        每人限購用這個規格在所有套裡認領的合計（BD-17）
        delta > 每套幾個 − 那一套已經有人拿的 → QUANTITY_EXCEEDED（remaining、bundle_id）；新明細帶 bundle_id
     mine   = 這張訂單在這個規格的非失敗明細（規格列已鎖住之後才讀）
     locked = Σ mine 中狀態不是 unordered 的數量
     cur    = Σ mine 的數量
     want.quantity < locked → 拒絕（OR-06，BELOW_LOCKED）
     delta = want.quantity - cur
     delta > 0：
        成員自己存而 spec 是代購商品的 → 拒絕（FailedPrecondition，PX-16）
        檢查每人限購：want.quantity <= spec.per_person_limit（有設才檢查）
        檢查數量上限（A-4）
        新增一筆明細：quantity = delta、status = unordered、ordered_at = now、
                      unit_price = 逐項定價時是規格目前的 price_final（PR-13）；訂單主人在 VIP 名單上而鎖住的規格列有 vip_price_final 時用它（VP-03）；整單結算時為空
                      unit_fee = 逐項定價時是規格目前的 proxy_fee_final；訂單主人在 VIP 名單上而鎖住的規格列有 vip_proxy_fee_final 時用它；整單結算時是 0
     delta < 0：
        need = -delta
        依 ordered_at 由晚到早、id 由大到小走過 mine 中 unordered 的明細：
           明細數量 <= need → 刪掉它（WHERE id = ? AND status = 'unordered'，檢查影響列數），need -= 數量
           否則 → 明細數量 -= need（同樣帶狀態條件），need = 0
  自己開、沒結算而且認領有變動的那一套，套用後本人至少留 1 個，否則 BUNDLE_OWNER（BD-20）
  有新明細時檢查金額上限（OR-21；主人的訂單用最壞情況，BD-14）
  更新聯絡方式與備註；有帶取貨方式就套用（A-3b）。團購的取貨時機是「貨到國內後」而請求帶了取貨方式 → 拒絕（InvalidArgument；到貨後用 UpdateMyPickup）
  若這次請求有列出規格、而套用後訂單**完全沒有任何明細**（連失敗的也沒有），而且本人不是任何一套的主人（BD-22）：
     套用取消訂單的條件（A-3c）；通過 → 刪除訂單，回傳「已取消」；不通過 → 整筆交易回滾並說明原因
     （例如「已有確認的付款，請聯絡主辦人」）
  只改聯絡方式或備註、沒有列出任何規格的請求，不會觸發取消。
交易結束
```

**AdjustOrder（管理員代為調整）與上面相同，只有這幾點不同：**
1. 不檢查團購是否實際開放中；草稿與已封存的仍然拒絕（`FailedPrecondition`）。
2. 不檢查每人限購數量，但把超過的規格放進回應的 `over_limit_spec_ids`。
3. 對方還沒有訂單時替他建立：對方必須是已存在、沒被停權的使用者；請求必須帶聯絡方式。管理員拿到對方的使用者 ID 的方法見 A-13「找使用者」。
4. **管理員調整時不檢查注意事項的同意，也不要求取貨方式**（`notice_agreed_at`、`pickup_type` 留空；成員之後第一次自己儲存時會被要求補上，見上面的檢查）。
5. 調整後即使沒有任何明細，也**不**刪除訂單（留下空的訂單；要移除請成員自己取消，或之後再加明細）。
6. **聯絡方式只在建立訂單時必填**：訂單已存在時請求可以不帶 `contact`，不帶就保留原本的；有帶就整份取代（上面「聯絡方式每次都必填」只適用 `SaveMyOrder`）。
   `AdjustOrder` 不收取貨方式（請求沒有這個欄位）；改取貨用 `SetOrderPickup`。
7. 代購商品只能放在提出者自己的訂單：鎖規格時比對的是**訂單主人**（請求的 `user_id`），不是呼叫者（PX-20）。經營者可以把它加量（PX-16 只擋成員自己存）。

回應帶完整的訂單（含應付金額、付款狀態、差額），前端不自己算。

### A-3b 設定取貨方式

```
（UpdateMyPickup、SetOrderPickup：交易一開始對團購列 FOR SHARE，見開頭「第 1 層」的表；再鎖訂單列）
type 必須是該團購 pickup_options 裡有的；不是 → 拒絕（InvalidArgument）
店到店而 info_mode == external_link：超商、門市、收件人、電話四個欄位一律清空（請求帶了也不報錯），沒有必填欄位（PK-05）
其他情況依 type 驗證必填欄位（PK-02）
type 與目前的不同（或原本沒選）→ order.pickup_type = type；order.shipping_fee = 該 pickup_option 目前的 fee
type 沒變 → 只更新收件欄位，shipping_fee 不動（主辦人之後改運費，不影響已經選好的人）
清掉不屬於這個 type 的欄位（例如從宅配改成自取要清地址）
存完的 type 不是店到店 → pickup_external_done_at 清成 NULL（UpdateMyPickup、SetOrderPickup、帶取貨方式的 SaveMyOrder 都一樣）
```

使用者端另有檢查：團購已封存，或訂單已有任何明細是發送完成 → 拒絕（PK-06，`FailedPrecondition`，沒有 reason；封存時連「我已填好」也拒絕）。管理端不檢查。
使用者端**不**檢查有沒有到貨：取貨時機是「貨到國內後」的團購，成員在貨到之前也可以先用 `UpdateMyPickup` 選（PK-04）；`needs_pickup_choice` 與首頁的提示只決定什麼時候提醒他。
（`SaveMyOrder` 在這種團購仍然不收取貨方式，見 A-3；前端的下單流程不顯示取貨區塊，選取貨在「我的訂單」頁。）

**外部連結模式的回應**：`Order.pickup` 只有 `type = STORE`，四個收件欄位是空字串；管理端看收件資料要到超商系統（主辦人自己的帳號）。

**取貨方式的備註（PK-08）**：`Order.pickup_note` = 這張訂單選的那一種取貨方式**目前**的 `pickup_options.note`（讀取時 JOIN，不存在訂單上）；還沒選取貨方式時是空字串。
主辦人拿掉某種取貨方式只在沒有訂單選它時才可能（GB-20），所以選定的那一種一定還在。

### A-3c 取消訂單（CancelOrder）

```
交易開始
  讀訂單的明細，取得它碰到的規格；依 spec_id 由小到大 FOR UPDATE 鎖住這些規格
  （鎖住訂單後重新讀到的明細若碰到先前沒鎖的規格 → 回 Aborted，讓用戶端重試）
  order = SELECT ... FOR UPDATE
  重新讀明細（鎖住之後）
  條件，任何一條不符就拒絕並說明是哪一條（依這個順序檢查，回第一個不符的）：
     團購實際開放中                                  # 不符 → FailedPrecondition，reason = NOT_OPEN
     本人不是任何一套（沒失敗）的主人                  # 不符 → FailedPrecondition，reason = BUNDLE_OWNER（BD-22）
     沒有已結算那一套的非失敗子項目                    # 不符 → FailedPrecondition，reason = BUNDLE_SETTLED（BD-18）
     所有非失敗明細都是 unordered                     # 不符 → FailedPrecondition，沒有 reason，訊息寫「已有商品下單完成，不能取消，請聯絡主辦人」
     沒有任何 status = 'confirmed' 的付款紀錄          # 不符 → FailedPrecondition，reason = HAS_CONFIRMED_PAYMENT
     沒有任何大於 0 的已確定分攤（cost_shares.amount > 0；0 元的不擋） # 不符 → FailedPrecondition，reason = HAS_CONFIRMED_SHARE
  DELETE FROM orders WHERE id = ?        # 明細、付款紀錄、加減項由外鍵一併刪除
交易結束
```

確認付款（A-6b）也會先鎖訂單列，所以「取消」與「確認付款」不會同時成功。

**指名一項商品的寫入（`UpdateProduct`、`DeleteProduct`、`ConvertProposedProduct`，PX-21）**：前兩者鎖法不變（團購列 `FOR SHARE`、規格列 `FOR UPDATE`），轉成上架商品見 A-22。讀到商品後先看：它是代購商品、呼叫者不是經營者也不是提出者 → `NotFound`，和不存在的商品一樣；其餘照商品寫入的權限（看不到團購 `NotFound`、不是經營者 `PermissionDenied`、已封存 `FailedPrecondition`）。

## A-4 數量上限的檢查（併發）

前提：呼叫的人已經在同一筆交易裡用 `FOR UPDATE` 鎖住這個規格的那一列。因為所有要檢查這個上限的路徑（SaveMyOrder、AdjustOrder）都先鎖規格列，同一個規格的檢查與寫入是排隊進行的。

```
spec.max_quantity 為空 → 通過
used = SELECT COALESCE(SUM(quantity), 0) FROM order_items
       WHERE spec_id = ? AND status <> 'failed'
used + delta > spec.max_quantity → 拒絕，錯誤訊息帶剩餘數量（max(max_quantity - used, 0)）
```

活動的名額上限相同：鎖 `event_items` 的那一列，加總 `registration_items.quantity`。

測試（OR-07）：建立上限 1 的規格，用 10 個 goroutine、10 位不同使用者同時呼叫 SaveMyOrder 各要 1 個；結果必須恰好 1 個成功、9 個收到「數量不足」，資料庫裡該規格的非失敗數量合計是 1。

## A-5 應付金額

```
goods(order):
  逐項定價：Σ 非失敗明細 (unit_price × quantity)
  整單結算：
     sub = Σ 非失敗明細 (規格的有效原始價格 × quantity)      # 十進位；有效原始價格見 A-2 的 PR-13
     依 A-2 用團購的報價匯率與進位設定把 sub 換算一次
     （訂單主人在 VIP 名單上且團購有 VIP 匯率 → 用 VIP 匯率，VP-05）

proxy_fee(order):                                             # 只算代購商品的非失敗明細（PX-28）
  逐項定價：Σ (unit_fee × quantity)
  整單結算（明細不存，讀取時算，PX-27）：
     固定：金額 × Σ quantity
     百分比：fee( 這些明細的原始價格小計，照上面的整單結算換算並進位一次 )   # fee 見 A-2
     不收：0

payable(order) = goods + proxy_fee + order.shipping_fee
               + Σ cost_shares.amount（這張訂單的）
               + Σ order_adjustments.amount（這張訂單的）
```

- 「主人是不是 VIP」跟著訂單一起讀（一次查全部訂單）；彙總查詢 `LEFT JOIN group_buy_vips`，兩邊結果必須一致。
- 不落地。列表頁要顯示很多張訂單時，用一條彙總查詢一次算出，不要每張訂單各查一次。
- `shipping_fee` 在還沒選取貨方式時是 0。
- OR-21 的上限檢查的是 `goods + proxy_fee`。費用分攤依商品金額比例時的權重只用 `goods`（PX-30）。
- 報名：`payable = Σ (unit_price × quantity) − registrations.discount_amount`；折扣在儲存報名時算好存起來，見 A-14。
- 這個函式（吃訂單與相關資料，回傳 `goods`、`payable`、付款摘要）全系統只有一份；分攤與加減項還沒有資料時以 0 帶入。

## A-6 付款狀態與差額

```
confirmed = Σ 已確認付款紀錄的 amount（管理員記的負數退款也算在內）
diff      = payable - confirmed            # 正數 = 應補，負數 = 應退

confirmed >  payable                    → 溢付
confirmed == payable                    → 已付清（payable 是 0、沒有付款紀錄時也算已付清）
confirmed <  payable 且 confirmed > 0    → 部分付款
confirmed <  payable 且 confirmed <= 0   → 尚未付款
```

- `payable` 不會是負數：A-5 算出來小於 0 時（負的加減項大於其他金額）以 0 計。四種情況涵蓋所有組合。
- 另外回傳 `pending_amount`（待確認付款的合計），讓畫面能顯示「已回報、待確認」。

### A-6b 付款紀錄的狀態

```
成員新增 → pending；同一張訂單（或報名）已有 10 筆 pending 時拒絕。成員改、刪：WHERE id = ? AND status = 'pending'，檢查影響列數。
成員新增、修改不看團購的狀態：開放中、已截止、已封存都可以（只要那張訂單是他自己的）。
管理員確認、退回、代記也不看狀態（PY-14）：已封存後才回報的付款，主辦人不必先還原就能處理。活動相同。
PaymentInput 的檢查（PY-05）：paid_at 必填、不可以晚於現在；method = cash 時 account_last5 不論帶什麼都存 NULL；method = transfer 時必須是五個數字；
method 必須是該團購（或活動）目前有開的付款方式，管理員代記與退款也一樣，否則 InvalidArgument；
成員送的 amount 必須大於 0（負數只有管理員代記的 AddOrderPayment、AddRegistrationPayment 可以，兩者都不收 0）。
每個吃 payment_id 的 RPC 先確認這筆屬於對的那一種：團購的 RPC 要求 order_id 非空，活動的要求 registration_id 非空；
不符就當成找不到（AZ-01）。
ConfirmPayment(payment_id, expected_amount)：
   鎖訂單列（或報名列）→ 鎖付款紀錄列
   狀態必須是 pending 或 rejected；amount 必須等於 expected_amount，不等 → 拒絕（成員在你確認的同時改了金額）
   status = confirmed、confirmed_at = now、confirmed_by = 呼叫者、清空 reject_reason
RejectPayment(payment_id, reason)：
   鎖訂單列 → 鎖付款紀錄列；狀態必須是 pending 或 confirmed
   status = rejected、reject_reason = reason、清空 confirmed_at 與 confirmed_by
AddOrderPayment（管理員代記）：
   鎖訂單列；新增一筆 status = confirmed、recorded_by = 呼叫者；amount 可以是負數（退款），不可為 0
```

回應裡的 `recorded_by_manager` = 這筆的 `recorded_by` 不是訂單（或報名）的主人。

## A-7 整批推進（AdvanceStatus 與 PreviewAdvance）

請求：`group_buy_id`、`from_status`、`to_status`、`lines = [(spec_id, quantity)]`。

- 虛擬碼裡的「記錄」每一筆都另外帶成員、明細的下單時間與原本的數量（見下面的說明與 `Allocation` 訊息）。
- 下面三條是「推進」的限制。`PreviewAdvance` 的 `to_status` 另外可以是「失敗」，那時改用 A-8 的限制與順序。
- `from_status` 只能是：未下單、下單完成、海外抵達、海外發送。
- `to_status` 只能是：下單完成、海外抵達、海外發送、國內抵達；而且順序要在 `from_status` 之後。
- 順序：未下單 < 下單完成 < 海外抵達 < 海外發送 < 國內抵達 < 發送完成。
- 已封存的團購拒絕寫入（`AdvanceStatus`、`FailSpecItems`），`PreviewAdvance` 照常可用；其他狀態都可以推進。

```
allocate(tx, lines, from, to, write):
  write 時：先依 spec_id 由小到大 FOR UPDATE 鎖住 lines 裡所有的規格列（開頭的規則 1），
            再依訂單 ID 由小到大 FOR KEY SHARE 鎖住這些規格在 from 狀態的明細所屬的訂單列
  所有規格的明細一次讀完（一條查詢，語句數不隨規格或明細的數量增加）：
     SELECT * FROM order_items
     WHERE spec_id IN lines 的規格 AND status = from
     ORDER BY spec_id ASC, ordered_at ASC, id ASC
     FOR UPDATE                             # 預覽時不加 FOR UPDATE
  對 lines 依 spec_id 由小到大，用該規格的那些明細：
     Σ items.quantity < line.quantity → 整批拒絕，指出是哪個規格、有多少
     remain = line.quantity
     對 items 依序，直到 remain == 0：
        item.quantity <= remain：
            write 時：UPDATE ... SET status = to WHERE id = ? AND status = from（檢查影響列數）
                      # 實作把全部要寫的明細收集起來，最後整批各一條語句：
                      # 整筆換狀態一條、拆出的原明細扣數量一條、新增拆出的明細一條，影響列數都要等於筆數
            記錄 (order_id, spec_id, quantity = item.quantity, split = false)
            remain -= item.quantity
        否則（要拆）：
            write 時：item.quantity -= remain          # 原明細留在 from
                      新增明細：同 order、product、spec、unit_price、unit_fee、ordered_at、bundle_id、bundle_fallback，
                                quantity = remain、status = to
            記錄 (order_id, spec_id, quantity = remain, split = true,
                  left_behind = 原本的數量 - remain)
            remain = 0
  回傳記錄
```

- **為什麼先鎖訂單列**：拆明細時新增的那一列有指向訂單的外鍵，會對訂單拿 `FOR KEY SHARE`。不先鎖的話，
  就變成鎖了明細才依規格的順序鎖訂單，和 `ConfirmCostShare`（依 ID 鎖全部訂單，A-9）同時執行時會死結。`FailOrderItem`（A-8）相同：先鎖訂單，再鎖明細。
- **先確認每個 `spec_id` 都屬於請求的 `group_buy_id`**（規格連到商品、商品連到團購，一條查詢查完）；有任何一個不屬於 → 整批回 `NotFound`（AZ-01）。預覽、推進、標記失敗都要。
- **套組子項目整批拒絕（BD-37）**：同一條查詢帶出規格有沒有「每套幾個」，有任何一個是套組子項目 → `FailedPrecondition`。預覽與寫入都一樣，在權限與存在之後、讀任何明細之前。套組整套處理，不依規格分配。
- `AdvanceStatus`：開交易，`allocate(write = true)`，任何一行失敗就整筆交易回滾。回傳分到貨的那些記錄。
- `PreviewAdvance`：不開寫入交易，`allocate(write = false)`。回傳**該規格在來源狀態的每一筆明細各一列**，依分配的順序：
  分到的（`quantity` > 0）、只分到一部分的（`split`）、還沒輪到的（`quantity` = 0）。每列帶成員的顯示名稱、
  那筆明細的下單時間 `ordered_at` 與原本的數量 `item_quantity`；`left_behind = item_quantity - quantity`。
  畫面上的「11/02 10:21 下單，訂 2 件」「還沒輪到」就是用這些欄位。IT-07 比對時只看 `quantity` > 0 的列。
- 數量不足時的錯誤：`ResourceExhausted`、`reason = QUANTITY_EXCEEDED`、`spec_id`、`remaining` = 該規格在來源狀態實際有的數量。
- 同一個請求裡同一個 `spec_id` 出現兩次 → 拒絕。`quantity` 必須大於 0。
- 下單時間相同時依明細 ID 排；ID 是隨機的，所以同一瞬間的先後是任意的，但每次查詢結果一致。這只影響時間完全相同的明細，可以接受。
- 併發測試（IT-06）：某規格在來源狀態有 5 個，兩個 goroutine 同時各推進 5 個；結果必須是一個成功、一個因數量不足被拒絕，目標狀態的數量合計是 5。

## A-8 標記失敗

**依規格（FailSpecItems）**：請求 `from_status`、`lines = [(spec_id, quantity)]`。`from_status` 可以是發送完成與失敗以外的任何狀態。

做法與 A-7 相同，只有兩點不同：排序改成 `ORDER BY ordered_at DESC, id DESC`（從最晚下單的開始），目標狀態是失敗。

標記失敗的預覽也用 `PreviewAdvance`：`to_status` 給「失敗」時，它照這一節的規則（來源狀態的限制、從最晚下單的開始）計算，回應的形狀相同。

**單筆（FailOrderItem）**：請求 `order_item_id`、選填 `quantity`。套組的明細一律拒絕（BD-37）。明細不能是發送完成或失敗。沒給 `quantity` 或等於明細數量 → 整筆標失敗；小於 → 依 A-7 的拆法拆出一筆失敗的。已封存的團購拒絕（`FailedPrecondition`）。`quantity` 小於 1 或大於明細數量 → `InvalidArgument`。

失敗後不必做別的事：數量上限、每人限購、應付金額都是讀取時排除失敗明細。

`FailOrderItem` 只帶 `order_item_id`：先由明細查到訂單與團購，對那個團購檢查權限（AZ-01）。

### A-8b 以人為單位出貨（MarkOrderDelivered）

```
交易開始
  由 order_id 查到團購，團購列 FOR SHARE；檢查權限（AZ-01）；已封存 → 拒絕（FailedPrecondition）
  讀這張訂單的明細，取得所有明細碰到的規格；依 spec_id 由小到大 FOR UPDATE 鎖住
  order = SELECT ... FOR UPDATE
  targets = 請求有列 order_item_ids → 那些明細（重複 → InvalidArgument；不屬於這張訂單 → NotFound）
            沒列 → 這張訂單所有 status = 'arrived_domestic' 的明細
  targets 是空的 → 拒絕（沒有可出貨的）
  每一筆的狀態必須是 ordered、arrived_overseas、shipped_overseas、arrived_domestic 之一，否則整筆拒絕
  UPDATE order_items SET status = 'delivered' WHERE id = ? AND status = <讀到的狀態>（檢查影響列數）
交易結束
```

**海外交付（IT-16）**：不另設資料，就是上面「請求有列 order_item_ids」那一條。
- 出貨頁預設只讓經營者勾國內抵達的明細；每個人的頁面上有一個「海外交付」開關（畫面上是「他在海外直接拿貨？」，有還沒到國內的明細才出現；只在經營者的出貨頁出現，預設關、不存檔，換下一個人時回到關）。
  打開後，下單完成、海外抵達、海外發送的明細也可以勾，送出時帶它們的 `order_item_ids`。未下單、失敗、發送完成的仍然不能勾。
- 後端不需要知道開關：`MarkOrderDelivered` 本來就只有這個團購的經營者能呼叫（AZ-01；別人被拒絕，回應碼照 AZ-01），成員端沒有任何 RPC 能把明細改成發送完成（OR-15）。
- 訂單上不記「這次是海外交付」：之後沒有任何計算用得到它。應付金額、付款狀態、首頁提示照常；費用分攤照常把這張訂單算進去（A-9 不加排除條件），
  主辦人要少收某人的國內運費或分攤，就在調整訂單頁記一筆負的加減項（AJ-05）。
- 測試 `TestRule_IT16_OverseasHandoverManagerOnly`：經營者帶一筆海外抵達的明細呼叫 → 成功、狀態變發送完成；同一個團購的成員（不是經營者）呼叫 → `PermissionDenied`（他看得到這個團購，AZ-01）、資料不變；
  之後對這個團購確定一筆依人頭的分攤 → 這張訂單也分到。

## A-9 費用分攤

```
twd(cost):
  cost.currency == 'TWD' → cost.amount 四捨五入到整數
  否則（必須等於團購的來源幣別）→ cost.amount × (gb.actual_exchange_rate ?? gb.exchange_rate)，四捨五入到整數

shares(cost):
  T = twd(cost)                   # T 超過 money.MaxAmount → InvalidArgument（預覽也是）
  participants = 這個團購裡至少有一筆非失敗明細的訂單
  weight(order):
     by_amount   → goods(order)（A-5）
     per_head    → 1
     by_quantity → Σ 非失敗明細的數量
  W = Σ weight
  W == 0 → 沒有人可分，回傳空（確定分攤時拒絕）
  每張訂單：share = (2 × T × weight + W) / (2 × W)       # 整數除法（無條件捨去）；這就是四捨五入、.5 進位
                                                        # T、weight、W 都是非負的整數；T × weight 可能超過 int64，乘除用 math/big
```

參與的訂單與各自的 weight 要用**同一條 SQL** 算出來（一次查詢、同一個時間點的資料），不要分開查再組合。

- 各自進位的結果加總可能比 `T` 多或少幾元；差額歸主辦人，獲利試算會如實反映。回應裡一併回傳 `T` 與各人合計，讓畫面能顯示這個差。
- `PreviewCostShare`：只計算，不寫入。
- `ConfirmCostShare` 先不用鎖查到團購、確認歸他管、費用可以確定；團購不是實際開放中而且有沒結算的套組時，**另開一筆交易**照 A-23 結算（BD-28）。
- `ConfirmCostShare`：交易內團購列 `FOR SHARE`，再 `FOR UPDATE` 鎖住該費用列 → `shared` 不是 true 或已確定過 → 拒絕 →
  依 ID 由小到大 `FOR UPDATE` 鎖住這個團購所有的訂單列（這樣同時間的取消會排在後面，並因為「已有確定的分攤」被擋下）→
  重讀團購：還有活著而沒結算的套組 → 實際開放中回 `FailedPrecondition`（BD-35），否則 `CONFLICT` →
  沒鎖到的訂單不參與；其中有套組明細的 → `CONFLICT`（換主人、移給別人可能剛把它搬過去）→
  計算 → 寫入 `cost_shares` → 設 `share_confirmed_at = now`。
- `UpdateCost`、`DeleteCost`：交易內團購列 `FOR SHARE`，再 `FOR UPDATE` 鎖住該費用列，`share_confirmed_at` 非空 → 拒絕。
- `UnconfirmCostShare`（決定）：交易內鎖法同上；沒確定過 → 拒絕（`FailedPrecondition`）；刪除該費用的所有 `cost_shares`，清空 `share_confirmed_at`。之後各人的應付金額自動少掉這一筆，以差額呈現。
- 訂單被取消（刪除）時，它的 `cost_shares` 一起刪除。
- 費用的每一個寫入都不看團購的狀態（CO-10）：已封存也可以記、改、刪、確定分攤與取消分攤。
- 參與分攤只看「有沒有非失敗明細」，**不看**怎麼收到貨：海外交付（IT-16）、自取、宅配都一樣（CO-03）。不要加排除的條件。
- **已確定的分攤金額從哪裡讀**：`ListCosts` 回傳的每一筆 `Cost`，在 `share_confirmed_at` 非空時帶 `confirmed_shares`（讀 `cost_shares` 表，
  每張訂單一列：`order_id`、成員、`amount`，依成員顯示名稱、再依訂單 ID 排序）與 `confirmed_shares_total`（這些 `amount` 的合計）；沒確定的兩者都是空的與 0。
  費用頁重新整理後就用它顯示「已確定分攤」的表。**不可以**用 `PreviewCostShare` 顯示已確定的金額：它是現在重算，訂單變動後會和定住的不同（CO-04）。
  `ConfirmCostShare` 的回應同樣帶定住的 `shares`。

## A-10 重新計價

只適用逐項定價的團購；整單結算或已封存的團購呼叫時拒絕（`FailedPrecondition`），預覽與套用都一樣。

```
preview:
  對每張訂單：
     old = payable(order)
     new = 把每筆非失敗明細的 unit_price 換成該成員目前價格（VIP 名單上且有 vip_price_final 用它，否則 price_final）、
           unit_fee 換成目前的每件代購費（VIP 同理，PX-26）後的 payable
     回傳 (order_id, 顯示名稱, old, new, new - old, 已確認收款, 新的差額, 待確認的付款合計)
  另外回傳整個團購的 old_proxy_fee_total、new_proxy_fee_total（proxy_fee(order) 換價前後的合計），
  以及 old_goods_total、new_goods_total：所有訂單的 goods(order)（A-5）換價前與換價後的合計
apply:
  交易內依序：團購列 FOR SHARE → 這個團購所有的規格列 FOR UPDATE（依 ID，開頭的規則 1）→ 所有的訂單列 FOR UPDATE（依 ID），
  再 UPDATE order_items SET unit_price = 該訂單主人目前的價格, unit_fee = 他目前的每件代購費（同上，LEFT JOIN group_buy_vips）
         WHERE 屬於這個團購 AND status <> 'failed' AND (單價或 unit_fee 和目前的不同)
  鎖到之後才出現的規格與訂單不改，那些訂單也不列在回傳裡
  回傳實際套用後每個人的金額（和預覽同樣的欄位）
```

預覽與套用之間若有人下單或改訂單，套用的結果會和預覽略有不同；回應以套用當下的實際結果為準。

回應欄位（`RepriceRow`）：`old_payable`、`new_payable`、`payable_change`（= new − old）、`confirmed_amount`、`new_difference`（= new_payable − confirmed_amount）、
`pending_amount`（這張訂單待確認付款的合計，同 A-6）；`RepriceOrdersResponse` 另有 `old_goods_total`、`new_goods_total`。
畫面上的金額都用這些欄位，前端不加減金額；「會變成應退 N 人、仍需補款 M 人」是依 `new_difference` 的正負數人頭，可以在前端數。
列的順序：依成員顯示名稱、再依訂單 ID。整單結算的團購呼叫 → `FailedPrecondition`（畫面在整單結算時不顯示重新計價的按鈕）。

主辦人的流程是：先改團購的報價匯率（商品價格依 A-2 重算）→ 預覽 → 確認套用。

## A-11 獲利試算

```
rate          = gb.actual_exchange_rate ?? gb.exchange_rate
goods_revenue = Σ 所有訂單的 goods(order)
proxy_fee_revenue = Σ 所有訂單的 proxy_fee(order)              # PX-31
share_revenue = Σ 已確定的 cost_shares.amount
adjustments   = Σ order_adjustments.amount
revenue       = goods_revenue + proxy_fee_revenue + share_revenue + adjustments

goods_cost    = round_half_up( Σ 非失敗明細 (規格的有效原始價格 × quantity) × rate )
other_costs   = Σ twd(cost)（所有費用，不論是否分攤）
cost          = goods_cost + other_costs

profit        = revenue - cost
```

另外回傳、但不計入獲利：成員付的國內運費合計（`Σ orders.shipping_fee`）、已確認收款合計、是否用到了報價匯率（因為沒填實際結匯匯率）。

## A-12 併發測試的寫法

- 用 `sync.WaitGroup` 加一個共用的起跑 channel，讓 N 個 goroutine 盡量同時呼叫**service 層**的方法，每個 goroutine 用自己的 context 與使用者。
- 連線池上限要大於 N，否則測的是排隊而不是併發。
- 斷言兩件事：成功與失敗的次數；資料庫的最終狀態。
- 每個併發測試跑 20 次都要過（`go test -count=20 -run 測試名稱`）才算穩定。

## A-13 登入、session、存取權杖與權限

各家的端點與參數以各家的官方文件為準；這裡只定共通流程。

### 環境變數

用到的設定（只寫名稱，值放在不進版控的 `.env`）。**這是全系統新增環境變數的唯一清單**：`.env.example`、`deploy/` 的設定與部署文件的清單都照這裡的名稱；
要新增設定時先加進這張表。表裡是程式讀的設定，加上備份與部署腳本讀的幾個 `BUYGO_*`；腳本與 compose 自己的其他變數寫在 `deploy/README.md` 或各腳本開頭。資料庫連線沿用現有的 `DB_*` 變數，不在這裡重列。

| 變數 | 用途 |
|---|---|
| `APP_ENV` | `development` 或 `production`；沒設視同 `production` |
| `PORT` | API 監聽的埠；沒設是 `8080`。必須是 1 到 65535 的整數，其他值拒絕啟動。開發環境沒設 `BUYGO_SITE_ORIGIN` 時，預設來源是 `http://localhost:<PORT>`（`cmd/seed` 也讀它來組登入連結）。正式部署的 Caddy 轉給 `api:8080`，不改它 |
| `BUYGO_SITE_ORIGIN` | 本站來源，例如 `https://example.com`；用於檢查 `Origin` 與組回呼網址、導回網址 |
| `BUYGO_DEFAULT_TIME_ZONE` | 預設時區（IANA 名稱，例如 `Asia/Taipei`）：新活動的初始時區，也是前端判斷「裝置的時區是不是不同」的基準（`GetMe` 回傳）；沒設是 `Asia/Taipei`，名稱不存在或是 `Local` 就拒絕啟動（EV-06） |
| `BUYGO_CONTACT_URL` | 網站經營者的聯絡網址（表單或社群頁，一定要 `https`），公開顯示在 `/privacy` 與 `/terms`，由 `GetMe` 回傳；`APP_ENV` 不是 `development` 時沒設就拒絕啟動 |
| `BUYGO_COOKIE_KEY` | 簽 `buygo_oauth` 用的金鑰，至少 32 個隨機位元組（base64）；`APP_ENV` 不是 `development` 時缺少或太短就拒絕啟動 |
| `BUYGO_DEV_LOGIN` | `true` 時開啟假登入；只在 `APP_ENV=development` 時允許 |
| `BUYGO_DISCORD_CLIENT_ID`、`BUYGO_DISCORD_CLIENT_SECRET` | Discord 登入。ID 與密鑰都沒設，那一家就不啟用；只設其中一個（ID 沒有密鑰，或密鑰沒有 ID）→ 拒絕啟動 |
| `BUYGO_LINE_CLIENT_ID`、`BUYGO_LINE_CLIENT_SECRET` | LINE 登入（LINE 的 channel ID 與 channel secret），規則同上 |
| `BUYGO_GOOGLE_CLIENT_ID`、`BUYGO_GOOGLE_CLIENT_SECRET` | Google 登入，規則同上 |
| `RATE_LIMIT_RPS`、`RATE_LIMIT_BURST` | 流量限制器對每位訪客的補充速度（每秒幾個請求，大於 0 的小數）與桶子大小（大於 0 的整數）；沒設是 100 與 200。值看不懂或不大於 0 就拒絕啟動；超過時回 429 |
| `BUYGO_TRUSTED_PROXY` | `true` 時流量限制器從 `X-Forwarded-For` 取用戶端位址；其他值或沒設時用連線位址。限制器數的「一位訪客」：IPv4 是一個位址；IPv6 是它的 /64 網路（一個用戶端通常拿到整個 /64，每個請求換一個位址不會得到新的額度）；IPv4 對映的 IPv6 位址（`::ffff:a.b.c.d`）算那個 IPv4 位址；位址後面的區域（`%eth0`）與連接埠不算；看不懂的字串照原樣當一位訪客。只有限制器這樣算，其他用到位址的地方不受影響。正式環境不論有沒有經過 Cloudflare，都由 Caddy 把訪客的位址放進這個標頭（`deploy/site.conf`），API 仍然只有一層代理 |
| `DB_MAX_OPEN_CONNS` | 這個 API 程序最多對資料庫開幾條連線，1 到 100 的整數；沒設是 20，其他值拒絕啟動。部署的 PostgreSQL 的 `max_connections` 是 40：每個 API 實例佔這個數字，另外留幾條給 `migrate`、備份與人工連線。只有 `cmd/server` 讀它；`cmd/migrate`、`cmd/seed`、`cmd/admin` 一次只用一條，直接用預設的 20 |
| `BUYGO_DB_LOG_LEVEL` | `error`、`warn`、`info`；沒設時開發環境 `info`、其他 `warn` |
| `BUYGO_S3_ENDPOINT` | 物件儲存的 S3 相容端點（本機是 compose 裡的替代儲存，正式是 R2；正式環境填 `http://storage:8333` 就是把圖片存在自己的主機，見 `deploy/README.md`〈自己存圖片〉） |
| `BUYGO_S3_REGION` | 簽章用的區域；沒設時用 `auto`（R2 的值） |
| `BUYGO_S3_BUCKET` | 圖片的儲存桶名稱 |
| `BUYGO_S3_ACCESS_KEY_ID`、`BUYGO_S3_SECRET_ACCESS_KEY` | 物件儲存的金鑰 |
| `BUYGO_IMAGE_PUBLIC_BASE_URL` | 圖片的公開網址前綴，例如 `https://img.example.com`；圖片網址 = 這個值 + `/` + 物件鍵 |
| `BUYGO_SMTP_HOST`、`BUYGO_SMTP_PORT`、`BUYGO_SMTP_USERNAME`、`BUYGO_SMTP_PASSWORD`、`BUYGO_MAIL_FROM` | 寄通知信（A-20）：郵件伺服器的主機名稱、連接埠、帳號、密碼與寄件人（`BuyGo <no-reply@example.com>` 或只有地址）。五個都沒設就不寄信，也不記下任何通知信；只設一部分、或值不能用就拒絕啟動。連接埠 465 從頭用 TLS，其他連接埠一定要 STARTTLS；只有 `APP_ENV=development` 連 `localhost`／`127.0.0.1` 可以不加密 |
| `BUYGO_MAIL_DAILY_LIMIT` | 選填：24 小時內最多寄幾封信，0 以上的整數；沒設或 0 是不限。值看不懂就拒絕啟動 |
| `BUYGO_DISCORD_WEBHOOKS` | `true` 時開啟 Discord 頻道通知（A-20）；其他值或沒設就關：沒有設定欄位、不記任何一列、發送的迴圈不啟動 |
| `BUYGO_DISCORD_WEBHOOK_BASE` | 只給開發與端對端測試：頻道訊息改發到這個 `http(s)` 來源（不含路徑）而不是 `https://discord.com`；儲存的網址與它的檢查不變。`APP_ENV` 不是 `development` 時有設就拒絕啟動 |
| `BUYGO_BACKUP_S3_BUCKET`、`BUYGO_BACKUP_S3_ACCESS_KEY_ID`、`BUYGO_BACKUP_S3_SECRET_ACCESS_KEY` | 備份用的私有儲存桶與它自己的金鑰；只有主機上的備份腳本讀，API 不讀 |
| `BUYGO_BACKUP_S3_ENDPOINT`、`BUYGO_BACKUP_S3_REGION` | 選填：備份桶的端點與區域，沒設時和圖片的相同；圖片存在自己的主機時端點必填，而且不能是這台主機。只有備份腳本讀 |
| `BUYGO_BACKUP_PING_URL` | 選填：備份的結果通知到這個網址（成功請求它，失敗請求它加 `/fail`）；只有 `backup.sh` 讀，API 不讀（`deploy/README.md`〈備份與還原〉） |
| `BUYGO_IMAGE_REGISTRY` | 兩個映像從哪裡拉；沒設是 `ghcr.io/hatsubosi`。只有正式的部署腳本讀，演練時換成臨時的登錄 |

登入方式的授權頁、換權杖、取使用者資料的網址不是環境變數：寫成常數，測試時直接改設定結構裡的欄位。
四個 `BUYGO_S3_*` 與 `BUYGO_IMAGE_PUBLIC_BASE_URL` 少任何一個時拒絕啟動，錯誤列出缺的全部名稱；只有 `APP_ENV=development` 且五個都沒設時，印警告並停用上傳（`UploadImage` 回 `FailedPrecondition`）。開發環境填了一部分不算停用，算設定錯誤。

### 登入、session 與權杖的流程

**開始（`GET /auth/{provider}/start?redirect=/路徑`，登入；`POST /auth/{provider}/link`，綁定）**
```
mode = login（GET /start）或 link（POST /link，只有個人頁的按鈕會送，受 Origin 檢查，必須已登入）
state = 32 個隨機位元組，base64url
把 {state, provider, mode, 開始時的使用者 ID（link 才有）, redirect, PKCE 的 verifier, 建立時間}
   用 HMAC-SHA256（BUYGO_COOKIE_KEY）簽章後放進 Cookie `buygo_oauth`
   （HttpOnly、SameSite=Lax、Path=/auth、10 分鐘）
redirect 的規則：必須以單一個 `/` 開頭；含 `//`、`\`、控制字元、換行的一律改成 `/`
支援 PKCE 的登入方式帶 S256 的 code_challenge（Discord 實作時查官方文件，支援就用；LINE、Google 支援）
302 到該登入方式的授權頁
POST /link 不 302：回 200、Content-Type: application/json、內容 {"url": "<授權頁的完整網址>"}，由前端 window.location 導過去
POST /link 沒登入 → 401（空內容）；Origin 不符 → 403（空內容）；provider 沒啟用 → 404
```

**回呼（`GET /auth/{provider}/callback?code=&state=`）**
```
讀 `buygo_oauth`：不存在、簽章不對、超過 10 分鐘、provider 不符、state 不等 → 清掉 Cookie，導向 state_invalid
網址帶了 error（使用者在登入方式那邊按了取消，通常是 error=access_denied）而沒有 code → 清掉 Cookie，導向 provider_denied
用 code（與 PKCE 的 verifier）向登入方式換權杖（帶用戶端密鑰），取得外部識別碼、顯示名稱、頭像、Email
   換權杖或取使用者資料失敗（連不上、非 2xx、回應缺識別碼）→ 清掉 Cookie，導向 provider_error；記一筆錯誤日誌（不記 code 與權杖）
identity = 找 (provider, subject)
mode == link：
   目前沒有 session，或 session 的使用者不是開始時的那一位 → 導向 link_session_mismatch，不建立任何東西
   identity 存在且屬於別人 → 導向 identity_taken（這個外部帳號已綁在別的使用者上）
   identity 存在且屬於自己 → 不做事
   identity 不存在、但目前的使用者已經綁過同一種登入方式的另一個外部帳號 → 導向 provider_already_linked
        （一種登入方式只能綁一個；要換必須先解除原本的）
   identity 不存在 → 建立，掛到目前的使用者
   不建立新的 session
mode == login：
   已有 session → 先刪除它（換人登入），再照下面做
   identity 不存在 → 建立使用者（顯示名稱照下面的「顯示名稱的整理」、頭像、Email，角色是 user）與 identity
   identity 已存在 → 不更新使用者的顯示名稱、頭像、Email（AU-13；使用者自己在個人頁改）
   使用者已停權 → 導向 suspended
   建立 session（見下），設 Cookie
清掉 `buygo_oauth`；redirect 再檢查一次規則，302 到 BUYGO_SITE_ORIGIN + redirect
```

**錯誤代碼**：上面的「導向某某代碼」一律是 302 到下表的網址，查詢參數名稱固定是 `error`，值是表裡的代碼（全小寫、底線分隔）。
這時**不**用 Cookie 裡的 redirect。前端的登入頁與個人頁讀 `error` 參數顯示對應的文字，顯示後用 `history.replaceState` 把參數拿掉。

| 代碼 | 情況 | 導到 |
|---|---|---|
| `state_invalid` | `buygo_oauth` 不存在、簽章不對、過期、provider 或 state 不符 | `/login?error=state_invalid` |
| `provider_denied` | 使用者在登入方式那邊取消或拒絕授權 | 登入：`/login?error=provider_denied`；綁定：`/me?error=provider_denied` |
| `provider_error` | 和登入方式換權杖或取資料失敗 | 登入：`/login?error=provider_error`；綁定：`/me?error=provider_error` |
| `link_session_mismatch` | 綁定流程回來時沒有 session，或已經換成別人 | `/login?error=link_session_mismatch` |
| `identity_taken` | 要綁的外部帳號已屬於別的使用者 | `/me?error=identity_taken` |
| `provider_already_linked` | 自己已經綁過這種登入方式的另一個外部帳號 | `/me?error=provider_already_linked` |
| `suspended` | 登入的使用者已停權 | `/login?error=suspended` |

前面都要加上 `BUYGO_SITE_ORIGIN`。`provider_denied`、`provider_error` 要分登入或綁定時，看已驗證的 `buygo_oauth` 裡的 mode。

**顯示名稱的整理**（只在建立使用者時做一次）：取登入方式給的顯示名稱（Discord 是 `global_name`），去掉前後空白；
空的就改用帳號名稱（Discord 的 `username`；LINE、Google 沒有另外的帳號名稱，跳過這一步）；還是空的就用「使用者」。
超過 50 個字（以字元計，見 OR-18）就取前 50 個字。頭像網址超過 2,000 字時不存（設成 NULL）。

**第一位系統管理員**：`go run ./cmd/admin promote <使用者 ID>`（正式環境是在主機上對 API 的容器執行同一個指令）。
它直接改資料庫裡那位使用者的角色，沒有對應的 HTTP 端點。使用者 ID 顯示在個人頁（可複製）。
之後的系統管理員由現有的系統管理員在畫面上授予。

**開發用假登入（`GET /auth/dev/login?name=…&role=…&redirect=…`）**：只在 `APP_ENV=development` 而且 `BUYGO_DEV_LOGIN=true` 時註冊這條路由。
`BUYGO_DEV_LOGIN=true` 而 `APP_ENV` 不是 `development`（包含沒設）→ 程式拒絕啟動。
參數：`name` 必填，去掉前後空白後 1 到 50 個字（以字元計），否則回 400；同一個 `name` 就是同一位使用者，顯示名稱也用它。
`role` 省略時是 `user`；只收 `user`、`organizer`、`sysadmin`，其他值回 400。每次假登入都把那位使用者的角色設成這次的 `role`。
`redirect` 照「開始」那一段的規則檢查，不合或省略就是 `/`；成功後建立 session、設 Cookie，302 到 `BUYGO_SITE_ORIGIN` + redirect。

**已啟用的登入方式（`GET /auth/providers`）**：回傳 JSON `{"providers": [...], "dev_login": true|false}`，只列有設定用戶端 ID 的登入方式。公開、不需登入。

**session**
- 產生與雜湊的函式（`NewSecret()` 回傳明文與雜湊、`HashSecret()`）放在 `domain/auth`，session、存取權杖、邀請連結共用；
  建立與刪除 session 的 service 方法與攔截器一起實作，登入端點與假登入都呼叫它。
- 明文：32 個隨機位元組，base64url；資料庫存 `SHA-256(明文)`。
- Cookie `buygo_session`：HttpOnly、SameSite=Lax、Path=/、`APP_ENV` 不是 `development` 時加 Secure、效期 30 天。
- 每次請求：以雜湊找 session → 過期就刪除並視為未登入 → 讀使用者（角色、停權）。
- `last_seen_at` 距今超過 1 小時才更新，並把 `expires_at` 延到 30 天後（滑動到期），但不超過 `created_at` 加 90 天。
  `expires_at` 有延的那一次，同一個回應**重新送** `buygo_session` Cookie（同樣的明文與屬性），`Max-Age` = 新的 `expires_at` − 現在（秒）。
  不重新送的話，瀏覽器在第一次設定的 30 天後就把 Cookie 丟掉，滑動到期不會發生。
- `sessions` 的 `created_at`、`last_seen_at`、`expires_at` 都由程式用注入的時鐘寫入（見開頭的「現在」）。
- 登出（`POST /auth/logout`）：刪除 session、清 Cookie。停權：刪除那位使用者所有的 session。
- 過期的 session（`expires_at <= now`）與過期超過 30 天的邀請（`expires_at <= now − 30 天`），由 API 啟動時與之後每 24 小時清一次。
  session 那一半是 `PurgeExpired`，邀請那一半在同一個排程裡；清除的函式吃 `now` 參數，測試用固定時鐘直接呼叫，不等排程。
  封存滿 90 天的收件資料與帳號後五碼（A-13b）也在這個排程裡，通知的每日清除（A-20）也是。
  另外有一個每分鐘的排程寄通知信（A-20），和每日清除各自獨立，寄信沒開時不跑；Discord 頻道通知另有自己的每分鐘排程（沒開就不跑），截止時間的掃描也是（寄信和 Discord 都沒開就不跑）。

**存取權杖**
- 格式 `bgo_` 加 32 個隨機位元組的 base64url；資料庫存 `SHA-256`。
- 請求帶了 `Authorization` 標頭就只走權杖驗證，不看 Cookie：不是 `Bearer bgo_…` 的格式、找不到、已撤銷、已過期 → `Unauthenticated`
  （不會退回去用 Cookie）。
- 通過後讀使用者（角色、停權）。`last_used_at` 距今超過 1 分鐘才更新。
- 用權杖驗證的請求不能呼叫的 RPC（TK-05）：`CreateAccessToken`、`UnlinkIdentity`、`AcceptManagerInvite`、`DeleteMe`、`TransferGroupBuy`、`TransferEvent`、`AddManagersFromFavorites`、`AddEventManagersFromFavorites`、`CreateManagerInvite`、`CreateEventManagerInvite`、`RequestEmailConfirmation`、`ConfirmEmail`、`UpdateNotificationSettings`、`SetGroupBuyDiscordWebhook`、`SetEventDiscordWebhook`、`SendGroupBuyDiscordTest`、`SendEventDiscordTest`，以及所有「限系統管理員」的 RPC。
  做法：攔截器把「這次是用權杖」記在身分裡；前面那幾個 RPC 在 service 開頭檢查（團購與活動的在 `checkSession`，查任何資料之前就回 `PermissionDenied`），「限系統管理員」那一級在攔截器直接擋。
  轉移與從常用管理員加人都不需要對方同意，邀請連結誰都能接受，權杖外流不能因此把團購送給別人或加進管理員。`RemoveManager`、`RevokeManagerInvite` 與 `UpdateMe`、`RevokeAccessToken` 仍可用權杖呼叫。
- 請求日誌不可以記 `Authorization` 與 `Cookie` 標頭。

**停權的人**：帶著有效的 session 或權杖、而使用者已停權 → 任何 RPC（包含公開的）都回 `PermissionDenied`、`reason = SUSPENDED`。
（停權當下 session 就被刪了，所以實際上多半是權杖才會走到這裡。）

**跨站請求**
- 以 Cookie 驗證的請求帶了 `Origin` 標頭時，`Origin` 必須等於 `BUYGO_SITE_ORIGIN`，否則拒絕。ConnectRPC 的呼叫全部是 POST，所以每一個 RPC 都會檢查；
  `POST /auth/logout` 與 `POST /auth/{provider}/link` 也要檢查。
- 以權杖驗證的請求不檢查 `Origin`。
- 不可以把任何 RPC 標成 `NO_SIDE_EFFECTS`（那會讓它能用 GET 呼叫，繞過這個檢查）。
- CORS：前端與 API 同來源。把現有的跨來源設定（允許帶憑證的那一段）整個移除；開發時也用反向代理維持同來源。

**攔截器裡的存取等級**
現有的產生器只認得「公開」「系統管理員」「需登入」三級（讀 proto 裡每個 RPC 上方的 `// Access:` 註解）。保留這個機制，細的權限（創建者、管理員、本人）在 service 層檢查。
公開的 RPC 仍要解析登入狀態（有就帶入），因為回應會依身分不同。
放進 context 的身分是一個小結構：使用者 ID、角色（文字）、這次是不是用權杖。

**請求裡的 ID（AZ-01）**
「創建者或管理員」指的是**某一個**團購或活動的。所以：

1. 請求帶的每一個 ID，都要連同它所屬的團購或活動一起查出來（一條查詢 JOIN 上去，例如
   `... FROM order_adjustments a JOIN orders o ON o.id = a.order_id WHERE a.id = ?` 取得 `o.group_buy_id`）。
2. 權限對**查出來的那個**團購或活動檢查，不是對請求裡另外帶的 `group_buy_id`。
3. 請求同時帶了上層的 ID 與下層的 ID 時（例如 `group_buy_id` 加一串 `spec_id`、`event_id` 加一串 `event_item_id`、
   `product_id` 加規格的 `id`、`order_id` 加 `order_item_ids`），每個下層的 ID 都必須屬於那個上層；有一個不屬於就整個請求拒絕。
4. `payments` 與 `manager_invites` 是團購與活動共用的表：團購的 RPC 只處理 `order_id`／`group_buy_id` 非空的列，活動的只處理另一種。
5. 不存在、型別不對、下層 ID 不屬於上層，回 `NotFound`。ID 屬於別的團購或活動時看呼叫者看不看得到它：看不到（例如別人的草稿）回 `NotFound`，
   不讓人分得出「存在但不是你的」；看得到（例如已開放，任何人都知道它存在）但不歸他管，回 `PermissionDenied`（開發者 2026-12-08 決定）。
   邀請、付款紀錄與加減項這類只有經營者或本人看得到的資料：別人的 ID 不論團購是否公開都回 `NotFound`
   （本人拿自己那一筆的 ID 來改，團購看得到時是 `PermissionDenied`）。

每個新增的管理端 RPC 都要補上 `TestRule_AZ01_ForeignIdsRejected` 的情況：用團購 A 的管理員身分，帶團購 B 的下層 ID 呼叫，必須被拒絕而且 B 的資料不變。

**找使用者（`UserService.LookupUser`）**
管理員替還沒有訂單或報名的人建單、創建者轉移團購時，需要對方的使用者 ID。做法：對方在自己的個人頁複製使用者 ID 交給管理員，
管理員貼上後呼叫 `LookupUser(user_id)`，回傳顯示名稱與頭像讓他確認是不是那個人。
只有「經營任何團購或活動的人」能呼叫；只能用完整的 ID 查，沒有依名字搜尋的功能（避免把所有使用者的名單交給任何一位管理員）。
對象被停權時照樣回傳（顯示名稱與頭像），`LookupUser` 不擋；替他建單時由 AdjustOrder 的「對方必須沒被停權」擋（A-3 的 AdjustOrder 第 3 點）。

### A-13b 封存滿 90 天後清掉收件資料、國內追蹤號碼、帳號後五碼與現場報名的名字、備註（GB-22、TN-07、EV-04）

```
ClearArchivedPersonalData(now)：cutoff = now − 90 天
  找出 archived_at <= cutoff、而且還有東西可清的團購（訂單有收件人、電話或地址，或訂單有國內追蹤號碼，或付款紀錄有後五碼，或還留著 Discord 網址或失效標記，或有提出還留著網址或備註，或代購商品與它的規格還留著來源連結，或還留著沒有待審核提出的人的 `proposers` 列）與活動（付款紀錄有後五碼，或現場報名有名字或備註，或還留著那兩欄）
  每一個各用一筆交易，照「共通：鎖的順序」：
     SELECT ... FROM group_buys（或 events）WHERE id = ? AND archived_at <= cutoff FOR UPDATE   # 剛被還原就跳過
     依 ID 由小到大鎖它的 orders（或 registrations）
     UPDATE group_buys（或 events）SET discord_webhook_url = NULL, discord_webhook_failed_at = NULL（NT-30；原本就是空的不動）
     UPDATE registrations SET walk_in_name = '', note = NULL WHERE user_id IS NULL AND (walk_in_name <> '' OR note <> '')   # 只有活動的現場報名（RG-21）
     UPDATE orders SET recipient_name = NULL, recipient_phone = NULL, address = NULL（原本就都是空的不動）
     UPDATE payments SET account_last5 = NULL（原本就是空的不動）
     DELETE FROM tracking_numbers WHERE order_id IN (SELECT id FROM orders WHERE group_buy_id = ?)   # 國內的；海外的（只有 group_buy_id）不動
     UPDATE proposals SET url = NULL, note = NULL（PX-37；原本就是空的不動）
     UPDATE products、product_specs SET source_url = NULL，只限這個團購的代購商品（proposed_by 有值）
     DELETE FROM proposers：這個團購裡沒有待審核提出的人
  一個失敗不影響其他的；錯誤合起來回傳，下一次排程再試
```

- 照「還有沒有東西可清」找，不另外記「清過了」：已封存的團購成員仍然可以回報付款（A-6b），那些後五碼下一次排程就清掉；沒有東西可清時什麼都不寫。
- 國內號碼（TN-07）和收件資料一樣處理：同時記上去的號碼不是在清掉之前（被清掉）就是在之後（下一次排程清掉）。
- 不改 `updated_at`：內容不是使用者改的。
- 代購的資料（PX-37）：接受時網址抄到商品上，經營者也可能放在規格上，所以三個地方都清；已轉成上架商品的是團購公開內容的一部分，不清。名稱、規格、價格、原因留著。`proposers` 的聯絡方式只用來在接受時替還沒有訂單的人建訂單，所以只留給還有待審核提出的人；還原之後那些提出仍可審，清過的網址是空的。寫提出的交易都要團購列 `FOR SHARE`，這裡握 `FOR UPDATE`，所以在鎖了訂單之後才動提出與規格不會互相等。
- 清掉之後的樣子就是「宅配但沒有收件人與地址」「店到店有門市但沒有收件人」「轉帳但沒有後五碼」。這三種平常存不進去（PK-02、PY-05），所以前端用它判斷「已清掉」，契約不加欄位。
- 現場報名（RG-21）沒有帳號可刪，所以名字和備註一起清：`walk_in_name` 寫空字串（不是 NULL，仍然是現場報名），畫面顯示「現場報名」；付款與出席紀錄留著，成員的備註不動。
- 清掉之後還原：訂單照常可以讀、確認付款、出貨；要改取貨方式時必填欄位要重新填（A-3b），運費不變。`SaveMyOrder` 沒帶取貨方式時照舊不檢查收件資料。
- 備份裡的舊資料照備份的保留天數過期，不另外處理。

### A-13c 刪除自己（DeleteMe，AU-15 到 AU-20）

使用者列不刪：訂單、報名、團購、活動與付款紀錄都指著它。改成清掉個資並寫入 `users.deleted_at`（時間用注入的時鐘）。

- 一筆交易，依「共通：鎖的順序」`FOR UPDATE`：他有訂單、開設、在 VIP 名單上、有提出或留過聯絡方式（`proposers` 與 `proposals` 的聯集：90 天清除之後有提出的人不一定還有 `proposers` 列）的 `group_buys`、他有報名或開設的 `events`、他的 `orders`、他的 `registrations`，最後是他的 `users` 列。
- 鎖完才重新讀，再照這個順序檢查：已刪除 → `Unauthenticated`；停權 → `PermissionDenied`；`confirm_display_name` 去掉前後空白後不等於目前的名稱 → `InvalidArgument`；
  AU-16、AU-17 的任何一項 → `FailedPrecondition` 帶 `DELETION_BLOCKED`。讀到沒鎖住的訂單、報名、團購（含有提出或聯絡方式的）或活動（鎖的途中才出現）→ `Aborted` 帶 `CONFLICT`。
- 已付清看 A-6 的差額：差額大於 0 就擋；只回報、還沒確認的不算付清。活動以 `end_time` 判斷，等於現在就算結束。
- 已封存的團購與活動一律不擋：主辦人已經結案，否則主辦人不處理時，這個人永遠刪不掉。
- 刪除管理員身分的同時，撤銷他做的、還沒用也還沒撤銷的邀請（GB-24，所有團購與活動）。這個 `UPDATE` 排在刪除 `group_buy_managers` 與 `event_managers` 之後，和 `RemoveManager` 一樣先動管理員列、再動邀請列（順序相反的話，刪除自己和「把同一個人移出管理員」會各拿一種列等對方）；它只動邀請列，不鎖別的團購或活動；接受邀請的交易先鎖團購、再鎖接受者的 `users` 列、最後鎖邀請（「共通：鎖的順序」）：別人接受他的邀請時在邀請列上等這個 `UPDATE`，之後重新判斷「還沒用」，所以被接受的邀請不會被撤銷成兩種狀態；他自己接受時在 `users` 列上等，刪除提交後回 `NotFound`。
- 提出（PX-38）：待審核與已拒絕的整列刪除；已接受的留著（它說明訂單上那項商品從哪來），清掉網址與備註；自己的代購商品與它的規格清掉來源連結，`proposed_by` 不動（清掉商品就變成人人看得到）；`proposers` 的列刪除。待審核的提出不擋刪除。
- `favorite_vips` 兩邊都刪；`group_buy_vips` 只刪他沒有訂單的團購的列（有訂單的保留，應付金額才不會變，AU-15）。
- 他每一張訂單的國內追蹤號碼（TN-07）在同一個交易裡刪除（連同備註），列只在握著他的訂單鎖時動；同一個團購別人的訂單與海外的號碼不動。
- 付款的 `account_last5` 與 `reject_reason`（PY-07，經營者退回時寫給本人的理由）在同一句 `UPDATE` 清掉，列與鎖和清後五碼的一樣（他的訂單與報名已鎖），不加鎖。退回的付款、金額與 `order_adjustments.label`（AJ-05）不動：刪除只在訂單都結清後才做，理由已經沒有用處，而調整說明解釋的金額還留在經營者的帳上。營運者重做（AU-20）走同一個 `Delete`，所以一樣清。
- 他**創建**的團購與活動的 `discord_webhook_url` 與 `discord_webhook_failed_at` 在清聯絡方式的同一句 `UPDATE` 清掉（NT-30），鎖的順序不變。
- 聯絡方式欄位不能是空的，所以平台寫 `other`、帳號寫「已刪除」。名稱寫「已刪除的使用者」。報到碼留著，它不含個資。
- `GetMyDeletionBlockers` 用同一個判斷，從一個快照讀，不上鎖。
- 營運者重做（AU-20，`cmd/admin delete-user`）走同一個 `AccountRepository.Delete`，鎖的順序和上面完全一樣，檢查也是同一個函式，只少了「本人這次請求」才有的三項：登入狀態、存取權杖、輸入名稱。停權、AU-16、AU-17 照擋。已刪除的和從來沒有的分開回報：`Delete` 回 `NotFound` 時再查一次 `deleted_at IS NOT NULL`（已刪除，不算失敗）。每個 ID 各開一筆交易；沒有任何跳過檢查的選項。
- **讀使用者一律加 `deleted_at IS NULL`**（`UserRepository`、系統管理員的清單與修改、代建訂單）。顯示訂單、報名、創建者時照舊帶出使用者，看到的是「已刪除的使用者」。
- 刪除前就放行的請求可能在刪除後才寫入。所以：新增會指著使用者的列（登入方式、登入狀態、存取權杖、管理員、創建者、常用管理員的兩邊）之前先呼叫 `lockLiveUser`（開團購時，創建者與寫進 `group_buy_managers` 的每一位管理員一起依 ID 由小到大鎖，每人一次，鎖在插入任何一列之前，所以一個剛刪除自己的人是 `NotFound`、整個開團購不做；創建者的常用 VIP（VP-12）在同一次依 ID 的鎖裡一起鎖，但其中已刪除的只略過、不擋開團購；活動的 `Create` 不寫管理員，只鎖創建者；RPC 目前只收設定，管理員都是之後以邀請或常用管理員加入，這是給儲存庫的保險）；本人改自己的訂單、報名與付款時，鎖住之後再看一次使用者是不是已刪除；改個人資料的 `UPDATE` 帶 `deleted_at IS NULL`。之後新增這類寫入要比照，並加進 AU-19 的測試。

## A-14 報名（SaveMyRegistration）與多項目優惠

請求：`event_id`、`items = [(event_item_id, quantity)]`（**完整清單**：沒列到的項目代表不報）、聯絡方式、備註、`notice_agreed`。

```
交易開始
  ev = SELECT ... FROM events WHERE id = ? FOR SHARE（鎖住之後才讀活動）
  請求裡的每個 event_item_id 都必須是這個活動的項目，否則回 NotFound（AZ-01）
  第一次報名：effective_status 必須是 open；清單是空的 → 拒絕（InvalidArgument，沒有東西可報）
  修改：effective_status 必須是 open 而且 ev.allow_modification（管理員走 AdjustRegistration，不檢查這兩項，但已封存的活動不能改，RG-20）
  請求裡同一個 event_item_id 出現兩次 → 拒絕
  先不加鎖讀一次目前已報的項目，只為了知道要鎖哪些
  依 event_item_id 由小到大 FOR UPDATE 鎖住「請求裡的項目」與「目前已報的項目」的聯集
  INSERT INTO registrations ... ON CONFLICT (event_id, user_id) DO NOTHING      # 帶聯絡方式、備註與 checkin_code = NewSecret() 的明文（QR-01）
  （「第一次」以這個 INSERT 有沒有實際插入為準；管理員先替他建過報名的不算第一次，照修改的條件）
  已存在的報名：用請求的聯絡方式與備註整份取代。聯絡方式每次都必填（RG-14）
  reg = SELECT ... FOR UPDATE；鎖住之後**重新讀**已報的項目，若和先前讀到的不同（有別的請求插隊）→ 回滾並重試一次；
        第二次還是不同 → 回 Aborted
  ev.notice_text 非空而 reg.notice_agreed_at 為空：請求沒帶同意 → 拒絕；有帶就記下時間（同 A-3）
  對每個請求的項目：
     quantity < 1 → 拒絕；item.allow_multiple 為否而 quantity > 1 → 拒絕
     old = 目前已報的名額（沒有就是 0）
     quantity > old → 名額檢查（A-4 的活動版，delta = quantity - old）
     quantity < 這個項目的 attended_quantity → 拒絕（FailedPrecondition，BELOW_ATTENDED，AT-02）
     已報過 → 只改 quantity，unit_price 不動
     沒報過 → 新增，unit_price = item.price
  目前已報、但請求裡沒有的項目 → 刪除；它的 attended_quantity > 0 → 拒絕（BELOW_ATTENDED）
  （上面兩處的 attended_quantity 一律用「鎖住報名列之後重新讀到」的值；刪除要寫成 DELETE ... WHERE attended_quantity = 0 並檢查影響列數）
  請求是空清單（而且不是第一次）→ 視同取消，套用 RG-10 的條件；不通過 → 回滾並說明原因
      檢查的順序固定：先看可不可以修改（NOT_MODIFIABLE）→ 再看已確認的付款（HAS_CONFIRMED_PAYMENT）→ 最後看已到名額（BELOW_ATTENDED）
  `CancelRegistration` 就是這條路徑：由 registration_id 確認是本人的報名後，做的事和送空清單完全相同
  reg.discount_amount = discount(reg)        # 用當下的優惠規則重算並存起來
交易結束
```

**AdjustRegistration（管理員代為修改）**：同上，但不檢查活動是否開放中與「允許報名者修改」；不檢查注意事項的同意；已封存的活動 → `FailedPrecondition`「活動已封存，不能再改報名」（RG-20；在權限檢查之後、持有活動列的交易裡檢查，替人建立報名也一樣）；
替人建立報名時請求必須帶聯絡方式，並同樣產生 `checkin_code`；對方必須沒被停權（RG-18）：新建的那一刻（插入報名列、外鍵對使用者列拿到 `FOR KEY SHARE` 之後）讀到對方的 `suspended_at` 不是空 → `FailedPrecondition`、整筆回滾，不寫報名也不占名額；對方已經有報名時照樣能改；已刪除的人在同一處回 `NotFound`（和 AdjustOrder 同樣：停權經 `change` 對使用者列拿 `FOR UPDATE`，和插入報名時外鍵拿的 `FOR KEY SHARE` 互斥，所以與停權同時發生的建立，結果是建立在停權之前或被拒絕）；空清單時不刪除報名（要移除用 `RemoveRegistration`）。折扣同樣在儲存時重算。

**AddWalkInRegistration、UpdateWalkInRegistration（現場報名，RG-21、RG-22）**：同一套鎖（活動 `FOR SHARE` → `event_items` 依 ID `FOR UPDATE` → 報名列 `FOR UPDATE` → 付款）與同一段名額檢查，但沒有使用者：不檢查停權、不記注意事項、沒有聯絡方式。
新增是一般的 `INSERT`（沒有 `ON CONFLICT`：同名的兩次是兩個人），所以前端不自動重送。修改只用 `registration_id`：活動由那一列查出來（AZ-01），之後一律用 ID 鎖與重讀，期間被移除回 `NotFound`。
現場報名不屬於任何人（RG-23）：成員的 `My…` RPC 碰不到它，非管理員用付款 ID 確認或退回時和別人的付款一樣回 `NotFound`。

**RemoveRegistration**：由 registration_id 查到活動並檢查權限（AZ-01）→ 已封存的活動 → `FailedPrecondition`「活動已封存，不能再改報名」（RG-20；在持有活動列的交易裡檢查）→ 鎖住它碰到的項目列 → 鎖報名列 →
已確認的付款合計不是 0 → 拒絕（`HAS_CONFIRMED_PAYMENT`；要先用 `AddRegistrationPayment` 代記一筆負數的退款，讓合計歸零）→
任何項目的已到名額大於 0 → 拒絕（`BELOW_ATTENDED`；要先用 `SetAttendance` 改回 0）→ 刪除報名。
報名項目與付款紀錄由外鍵一併刪除；畫面要在確認對話框裡說明這一點。

```
discount(reg):
  n        = 報名項目的不同項目數
  subtotal = Σ (unit_price × quantity)
  d        = 所有 min_distinct_items <= n 的規則中最大的 discount_amount（沒有符合的就是 0）
  回傳 min(d, subtotal)
```

折扣在每次儲存那筆報名時（成員自己存，或管理員代改）依當下的優惠規則算出，存在 `registrations.discount_amount`。
之後主辦人改優惠規則，已存的報名不變；那位成員下次修改報名時才用新的規則重算。這和「價格在加入當下定住」是同一個原則。

### A-14b 出席與報到碼（AT-01 到 AT-03、QR-01、QR-02）

```
SetAttendance(registration_id, entries)：
   由 registration_id 查到活動並確認呼叫者是經營者（AZ-01）；活動已封存 → FailedPrecondition
       （其他狀態都可以：活動通常在報名截止之後才舉行）
   entries 是空的、同一個 event_item_id 出現兩次 → InvalidArgument
   交易開始；活動列 FOR SHARE，再 SELECT 報名 FOR UPDATE（和 A-14 鎖同一列，所以不會和改名額數的請求交錯）
   對每個 entry：這筆報名沒有這個項目 → NotFound；attended_quantity 不在 0 到 quantity 之間 → InvalidArgument
       entry.expected_attended_quantity 和資料庫現在的值不同 → 整個請求回滾，回 Aborted（CONFLICT）
           （另一位幫手剛改過。前端收到後重新讀這筆報名、顯示最新的數字，由使用者再按一次；不自動重送）
       值和原本不同才更新：attended_quantity、attended_at = now、attended_by = 呼叫者
   交易結束，回傳整筆報名

GetRegistrationByCheckinCode(code)：
   reg = SELECT ... WHERE checkin_code = ?；找不到 → NotFound
   呼叫者不是 reg 那個活動的經營者 → 回和上面完全相同的 NotFound（QR-02）
   回傳報名（含付款紀錄與金額摘要；checkin_code 欄位是空字串）
```

- 報到碼是查詢用的號碼牌，不是憑證：拿到別人的碼什麼都做不了，只有經營者登入後查得到東西。所以存明文、可以重複顯示，也不設期限。
- 現場報名（RG-21）的列也有報到碼（欄位不為空），但沒有「本人」，所以不會回給任何人。
- `Registration.checkin_code` 只在限報名者本人呼叫的 RPC（`SaveMyRegistration`、`GetMyEventRegistration`、`GetMyRegistrations`、
  三個 `…MyRegistrationPayment`）回給本人；管理端的回應一律清成空字串。`RegistrationItem.attended_by` 相反：只在管理端的回應裡有值。寫成一個轉換函式的參數，不要每個 handler 各自處理。
- 成員取消報名（A-14 的空清單路徑）的檢查順序以 A-14 寫的為準：可不可以修改 → 已確認的付款 → 已到名額（`BELOW_ATTENDED`）。
- `ListEventRegistrations` 的 `attendance`：從 `event_items` LEFT JOIN `registration_items`，依項目的排序回傳每個項目的名稱、
  有報這個項目的報名筆數、`COALESCE(SUM(quantity), 0)`、`COALESCE(SUM(attended_quantity), 0)`；涵蓋整個活動，不受篩選與分頁影響，沒有人報名的項目也要有一列。
  `total_count`、`not_fully_paid_count`、`not_fully_attended_count` 同樣是整個活動的筆數，給篩選鈕上的數字用。
  `query` 比對顯示名稱（現場報名比對填的名字）與聯絡方式的帳號，不分大小寫的部分比對（沒有 QR 時，現場靠它找人）；也比對這個人每一筆付款紀錄（任何狀態）的帳號後五碼，部分相符就算（PY-16）。
  `payment_totals`（PY-15）：和篩選數字在同一趟迴圈裡累加，在 `query`、篩選與分頁之前；每筆報名的數字來自它的付款摘要（A-6），待確認的筆數來自它的付款紀錄，沒有另外的查詢；已封存的活動照樣回傳。
- 付款的篩選（活動的付款確認頁 `/manage/e/:id/payments` 用）：`payment_pending_only` = 至少有一筆待確認的付款紀錄；`overpaid_only` = 付款狀態是溢付（應退）。
  回應的 `payment_pending_count`、`overpaid_count` 和其他篩選數字一樣是整個活動的筆數。多個篩選同時給時取交集。
- 排序：報名的建立時間舊到新、再依 ID（篩選與分頁都用同一個排序）。
- `Event.pending_payment_count`（只在 `can_manage` 為真時有值）：這個活動待確認的付款紀錄筆數，給活動管理分頁列「付款 N 待確認」的徽章；`ManagerEvent.pending_payment_count` 是同一個數字。
- 報到碼會出現在網址裡。整站的回應加上 `Referrer-Policy: same-origin`（在反向代理設定，見 `deploy/site.conf`），存取日誌不必特別遮：碼本身不是憑證。
- 已封存的活動呼叫 `SetAttendance` → FailedPrecondition，沒有 reason，訊息寫「活動已封存，不能再改出席紀錄」。
- QR 的內容是網址 `{BUYGO_SITE_ORIGIN}/checkin/{checkin_code}`。主辦人用手機內建的相機掃就會開到這一頁。報名與出席頁另有「掃報到碼」：在網頁裡開相機，讀到的字要是 `/checkin/<碼>` 的網址才拿那個碼呼叫 `GetRegistrationByCheckinCode`，回來的報名是這個活動的才顯示、登記照舊走 `SetAttendance`；掃碼本身不寫入任何東西，後端沒有為它加東西（`docs/frontend.md`「掃報到碼」，決定第 103 條）。

### A-14c 取貨碼（QR-03、QR-04）

```
GetOrderByPickupCode(code)：
   沒登入 → Unauthenticated（在任何查詢之前）
   order = SELECT id, group_buy_id ... WHERE pickup_code = ?；找不到 → NotFound
   呼叫者不是 order 那個團購的經營者 → 回和上面完全相同的 NotFound（QR-04）
   回傳 group_buy_id 與 order_id（其他資料由出貨頁用 GetOrder 讀）
```

- 取貨碼和報到碼是同一種東西：查詢用的號碼牌，不是憑證，所以存明文、可以重複顯示、不設期限。下單（`SaveMyOrder`）與管理員代建（`AdjustOrder`）寫入新訂單列時產生，之後沒有任何路徑會改它。
- `Order.pickup_code` 只在限下單者本人呼叫的 RPC 回給本人，和 `checkin_code` 一樣寫成一個轉換函式的參數。
- 查詢是一筆唯讀交易（REPEATABLE READ），不鎖任何列。已封存的團購照樣查得到。
- QR 的內容是網址 `{BUYGO_SITE_ORIGIN}/pickup/{pickup_code}`。經營者用手機內建的相機掃就會開到這一頁，查到後換到那張訂單的出貨頁（`replaceUrl`，返回不會繞回這一頁）。目前沒有網頁內的掃描器。

## A-15 首頁

**首頁只含「所有人」看得到的**（GB-25、EV-07、HM-04）：主打與列表（含列表的總數）的查詢都帶 `visibility = 'everyone'`，與狀態的條件寫在一起，對任何呼叫者都一樣；`signed_in` 的不出現，主打會跳過它去選下一個。（`group_buys_status_deadline_idx` 與活動對應的索引沒有改；多出來的條件只是再過濾已經篩出的列。）

**主打（GetHomeFeatured）**
```
團購：visibility = everyone 且 status = open 且 (deadline 為空或 deadline > now)
      排序：有截止時間的在前、截止時間由近到遠；都沒有截止時間時依建立時間新到舊；截止時間相同時也依建立時間新到舊；仍相同時依 ID
      取第一個
沒有 → 活動：同樣的條件與排序（用 registration_deadline），取第一個
都沒有 → 回傳空
```

**團購列表的排序**（`ListGroupBuys`，只列「所有人」看得到、實際開放中與實際已截止的；活動同）：
1. 實際開放中的在前：有截止時間的依截止時間由近到遠，接著沒有截止時間的依建立時間新到舊。
2. 實際已截止的在後：依截止時間由近到遠往回（最近截止的在前）；沒有截止時間的（主辦人手動改成已截止）排在這一段最後，依建立時間新到舊。
3. 截止時間相同時依建立時間新到舊，再依 ID 排，讓分頁結果穩定。

`ListManagerGroupBuys`（我經營的）依建立時間新到舊、再依 ID；`include_archived` 為否時不含已封存。
`ManagerGroupBuy.item_quantity` = 這個團購所有訂單的**非失敗**明細數量合計；`order_count` = 訂單數（含沒有明細的空訂單）。

**我要處理的事（GetMyTodos）**分兩部分。第一部分看本人的訂單與報名，**團購或活動已封存的不列入**（主辦人已經收攤；成員仍然可以回報付款，見 A-6b；活動的部分由開發者 2026-12-14 決定）：
- 該選取貨方式：`pickup_type` 為空，而且（團購的時機是下單時，或已有明細是國內抵達）。
- 應補：`diff - pending_amount > 0`（A-6；已回報、等主辦人確認的不再催，退回後會再出現），而且（收款時機是訂時先收，或已有明細是國內抵達或發送完成）。
- 到超商系統填寫：取貨方式是店到店、該團購店到店的 `info_mode` 是外部連結、已有可用的連結（個別的或全團共用的）、`pickup_external_done_at` 為空。

報名只有「應補」一種，條件是活動沒有封存，而且 `diff - pending_amount > 0`。「應補」顯示的金額是 `diff - pending_amount`（還沒付也還沒回報的部分）。

第二部分看呼叫者創建或管理的團購與活動（`creator_id` 或管理員名單，系統管理員不因角色列入）：有 `pending` 的付款紀錄時各一件，帶筆數，**已封存的照列**（PY-14：封存後成員照樣回報、管理員照樣要確認）。和第一部分一樣由目前的資料算出，確認或退回後自己消失。同樣這些人經營的團購有 `pending` 的提出、團購沒封存時各一件，帶筆數（PX-36；封存後不能審，所以不列），接受、拒絕、撤回後自己消失。順序：本人的訂單、本人的報名、團購的待確認付款、團購的待審核提出、活動的待確認付款，各依建立時間新到舊。

`GetMyOrders` 的排序：有上面任何一項要處理的訂單排前面，其餘依建立時間新到舊。
每張訂單帶團購的 `group_buy_status`（實際狀態，A-1；含已封存）與 `group_buy_deadline`（沒有截止時間就不帶）（OR-19）。
團購用一次批次載入（`IN`），不在迴圈裡每張訂單各查一次；`GetMyTodos` 走同一段讀取。
報名同樣帶 `event_status` 與 `event_registration_deadline`（RG-15）。

## A-16 批次建立商品（BatchAddProducts）

```
請求：group_buy_id、products[]（名稱、原始價格、說明、圖片網址、來源連結、覆寫的匯率與進位、
       specs[]：名稱、自訂的原始價格、數量上限、每人限購、圖片網址、來源連結）、dry_run
products 超過 100 個（`MaxBatchProducts`）→ InvalidArgument，整個請求拒絕
逐項驗證，把錯誤收集成 [(第幾項, 欄位, 訊息)]，不要遇到第一個錯就停：
   名稱必填；原始價格與覆寫的匯率照 A-2 的「十進位字串的解析」（超過位數、格式不對都算錯）；
   規格照 A-1e（有多個規格時每個都要有名稱、名稱不重複；只有一個而名稱是空的就是預設規格）；數量上限若有必須 >= 0、每人限購若有必須 > 0；
   規格自訂的原始價格照 A-2 解析，預設規格給了就是錯（PR-13）；
   團購是整單結算而商品帶了覆寫的匯率或進位 → 錯（PR-11）；
   image_key 有給時照 A-16b 的「掛上物件鍵」檢查（格式、是呼叫者自己上傳的、物件存在且符合限制）；
   網址照 UR-01（只收 https、最長 2,000 字、要有主機名稱）；文字長度照資料表的上限（以字元計，OR-18）
錯誤的欄位（BatchItemError）：product_index、spec_index 從 0 開始（錯在商品本身時 spec_index = -1）；
   field 用 proto 的欄位名，不帶序號，例如商品的 "price_original"、規格的 "max_quantity"（是哪個規格看 spec_index）
有任何錯誤 → 回傳錯誤清單，不寫入（不論是否 dry_run）
dry_run → 回傳「會建立的內容」（含算好的台幣價格），不寫入
否則 → 一筆交易內全部建立
```

圖片網址：agent 給的是外部網址。第一版直接把外部網址存起來顯示（欄位另存，不經過物件儲存）；這一點記在 [decisions.md](decisions.md)（第 24 項）。

UR-01 適用所有網址欄位，不只批次建立：`AddProduct`、`UpdateProduct` 的來源連結與外部圖片、取貨方式的共用連結、`SetOrderPickup` 的個別連結。
驗證寫成一個函式（用標準函式庫解析網址），每個入口都呼叫它。

### A-16b 圖片上傳

圖片經過 API 上傳，由伺服器檢查、轉檔後才存（開發者 2026-12-17 決定；之前是瀏覽器用限時網址直接傳到儲存桶）。

```
讀請求本文之前，只看標頭，依這個順序檢查（UP-02）；前面的答案先出，後面的什麼都不會透露：
   1. 要登入、沒被停權，否則 Unauthenticated / PermissionDenied（沒登入的人只會聽到「要登入」，不論團購存不存在）
   2. 要是主辦人、系統管理員或任何團購、活動的經營者（UP-01），否則 PermissionDenied
   3. 這位使用者過去 24 小時的次數還沒用完，否則 ResourceExhausted「今天的上傳次數已達上限」
       這裡只問不取（`UploadQuota.Full`，唯讀）；真正占一次的是下面 UploadImage 的 Take（同一把鎖裡檢查加記錄）
       兩個請求可以同時通過這一關而只剩一次額度；第一個 Take 成功，第二個在那裡被拒絕，所以上限仍然不會被突破
       計數服務沒有回應時這一關放行，由 Take 回 Unavailable
   4. Content-Length 大於這個路徑的請求上限（14 MiB：10 MiB 的圖片用 JSON 的 base64 傳剛好放得下；其他請求維持 1 MiB，OR-18）
       → ResourceExhausted「圖片超過 10 MiB，請換一張」
   以上四關都不讀本文、也不排隊；拒絕之後伺服器不把本文讀完（不「排空」）。
       net/http 在本文還有 256 KiB 以上沒讀時，回答裡加 `Connection: close`，送完回答再關連線（先半關閉、等 0.5 秒，避免 RST 把回答沖掉）；
       HTTP/2 則在回答之後重設這條串流。2026-12-18 實測（curl 1 MB/s，Chrome 159，直連與經過 Caddy，HTTP/1.1 與 HTTP/2）狀態碼都收得到。
       以前讀完整個本文（最多 14 MiB）才讓回答出去：慢的上傳線路會先撞到 30 秒的讀取逾時，畫面看到的是網路錯誤，不是拒絕的原因
   沒有 Content-Length（分塊傳輸）的請求照常讀，讀到上限就停，回同一句「圖片超過 10 MiB，請換一張」；格式只能看位元組才知道，所以格式不對、圖片超過 10 MiB、檔案損壞仍然是讀完本文才拒絕（UploadImage）
   同時最多 8 個上傳請求，其他的等（最久 20 秒），等的時候不讀本文；等不到就回 ResourceExhausted（HTTP 429），
       帶 `Retry-After: 5`，訊息「上傳圖片的人太多，請稍後再試」（UP-03）
   同一位使用者同時最多 2 個（UP-04）：先取這位使用者的位子，再取上面的共用位子，所以等自己位子的人不占共用位子；
       一樣最久等 20 秒，等不到回 ResourceExhausted、`Retry-After: 5`，訊息「你同時上傳的圖片太多，請等前面的傳完再試」
       使用者是誰由 `AuthInterceptor.AdmitUser` 在第 1 關告訴閘門；位子記在 API 行程的記憶體裡（`memory.Seats`），沒有位子的使用者不留紀錄，和每日次數一樣開 N 份時各份各算
       20 秒要比伺服器的讀取、寫入逾時（各 30 秒）短得多（程式碼裡用編譯期檢查，差距至少 5 秒）：
       逾時之後連線就寫不出東西，用戶端只會看到空回應，或代理伺服器的 502，畫面變成「連不上伺服器」；
       回 ResourceExhausted 而不是 Unavailable，是因為畫面只對前者照樣顯示伺服器的句子（2026-12-18 決定）
   拿到位子之後，閘門把這個請求的讀取逾時改成 2 分鐘、寫入逾時改成 4 分鐘，取代伺服器的 30 秒（手機傳 10 MiB 比較久；`cmd/server/upload_gate.go`）

UploadImage(purpose, image)：
   image 是 0 位元組或大於 10 MiB → 拒絕
   這位使用者過去 24 小時已經存了 100 張 → 拒絕（ResourceExhausted，沒有 reason，訊息寫「今天的上傳次數已達上限」）
       先占一次；還沒解開圖片就被拒絕（不是圖片、太大、等不到額度）或存不進儲存服務時退回
       已經解開才失敗的（檔案損壞、請求中途取消）不退回：伺服器已經做了工，不然損壞的檔案可以不限次數地送
       計數放在 API 行程的記憶體裡（見下面的「每日上限的計數」），不查資料庫
   看檔案開頭判斷是不是 JPEG、PNG、WebP（不看用戶端說的類型）→ 不是就拒絕
   先只讀檔頭：超過 4000 萬像素，或這一張要用的記憶體（下一行的算法）超過 240 MiB → 拒絕
   等到有足夠的記憶體額度（全部轉檔合計 240 MiB，每張算「解開的大小 + 60 MiB + 跟邊長成正比的部分」，所以同時最多 4 張）
       跟邊長成正比的部分：長邊每個像素 96 位元組（縮放用的），加上寬度每個像素兩列（解碼器自己留的）
       一般的照片這部分不到 1 MiB，解開後 179 MiB 以內的照樣收；又細又長的圖才有差：
       1×3900 萬像素的 PNG 檔案不到 1 MB、解開 149 MiB，縮放卻要 3.7 GB（2026-12-18 實測），照這個算法會被拒絕
       交錯式（interlaced）的 PNG 解開時多占一半，「解開的大小」照 1.5 倍算
   解碼 → 長邊縮到 1600 以內 → 照 EXIF 方向轉正 → 存成有損 WebP，品質 85
       中繼資料（拍攝地點等）全部去掉；只留下不是 sRGB 的 RGB 色彩描述檔（例如 iPhone 的 Display P3），少了它顏色會變淡
       已經是長邊 1600 以內、1 MiB 以內、沒有中繼資料的有損 WebP → 原樣存，不再壓一次
           （整個檔案要和我們自己會寫出來的排法逐位元組相同，多任何一段就重新轉檔；藏在壓縮資料裡面的位元組分辨不出來，接受）
   key = {purpose}/{使用者 ID}/{隨機 uuid}.webp        # 不採用用戶端給的檔名，每次都是新的，所以可以讓瀏覽器一直快取
   purpose = cover 時另做 JPEG 副本（PV-07）：同一份記憶體額度裡、WebP 編完之後做；轉正後長邊縮到 1200（不放大、不裁）、
       透明處墊白、JPEG 品質 85，非 sRGB 的色彩描述檔寫成一段 APP2；原樣存的 WebP 也做。JPEG 做不出來 → 只有 WebP，不算錯
   儲存順序：Put WebP（失敗就回錯，後面不做）→ Put 副本（key 的 .webp 換成 .jpg）→ 寫 image_previews（檔案 uuid、寬、高、現在）
       後兩步共用一個 5 秒的期限；失敗只記 log，上傳照樣成功，仍算一次
   回傳 key 與公開網址

把 key 掛到團購、商品、規格上時（UpdateGroupBuy、AddProduct、UpdateProduct…）：
   key 沒變 → 不檢查
   key 的格式不對，或中間那段不是呼叫者的使用者 ID → 拒絕
   向儲存服務查這個物件（HEAD）：不存在 → 拒絕。只有 API 能寫入儲存桶，所以大小與類型不用再查
```

網頁先在瀏覽器把長邊縮到 1600、存成品質 95 的 JPEG 再上傳（HEIC 也在這裡轉檔）；已經在 1600 與 10 MiB 以內的 JPEG、PNG、WebP 原樣上傳。
用 95 是因為伺服器還會再壓一次：2026-12-17 用有小字的商品圖比較，先壓成 85 再轉 WebP，放大兩倍時紅底文字旁多一點雜訊（SSIM 0.967，95 是 0.972），而存下來的檔案一樣大。
3600 萬像素的照片在 2 顆處理器上約 1.3 秒、200 MB 記憶體；網頁縮過的約 0.3 秒、50 MB。

**每日上限的計數**：不新增資料表。`UploadService` 只認 `UploadQuota` 介面（取一次、退回一次），現在用的是記憶體裡的計數器（`internal/adapter/memory`，流量限制器也在那裡）：`map[使用者 ID] → 這個人最近上傳的時間的清單`，用一把 mutex 保護。
每次 `UploadImage`：先丟掉清單裡早於「現在 − 24 小時」的時間 → 剩下的已經有 100 個就拒絕 → 否則加入現在的時間再處理（檢查與加入在同一把鎖裡，同時送出的請求不會超過）。
清單變空的使用者從 map 裡刪掉。「現在」用注入的時鐘。
這個做法的限制（開發者 2026-12-15 接受）：API 重新啟動後計數歸零；開 N 份 API 時各算各的，上限最多變成 N 倍（每人每天 100 × N 個），流量限制也一樣。
要共用時，用資料庫或 Redis 寫同樣的方法，在 `cmd/server/main.go` 換掉；計數的服務沒有回應時，上傳會被拒絕（`Unavailable`），流量限制則放行並留下錯誤紀錄。

### A-16c 清除沒人引用的圖片

`admin prune-images [--apply] [--last-backup <RFC 3339>] [--max-move N]`（UP-05～07），在 API 容器裡手動執行，報告寫到標準錯誤。刪掉的圖片救不回來，所以先搬進 `trash/`，「什麼時候搬的」就是 `trash/` 物件自己的 LastModified，兩次執行之間不記任何狀態。

```
取 PostgreSQL advisory lock（整個執行期間占一條連線；和 A-16d 同一把）；被占走 → 拒絕
REF：一個 REPEATABLE READ、唯讀交易讀四個物件鍵欄位，加上目前 schema 每個文字、JSON（含陣列）欄位裡所有 uuid 樣子的字串
   K 被引用 ＝ 某個鍵欄位等於 K，或 K 的檔案 uuid 在那些字串裡；單一鍵的再次詢問用同一條規則、一句 SQL
   REF 裡一張圖片都沒有 → 拒絕（空的或接錯的資料庫不能決定刪什麼）
列出整個桶（列不完整就拒絕）
   清單裡有任何物件（`prune-clock` 除外）沒給修改時間 → 拒絕整次執行
   下面的 K 是 WebP 原圖的鍵，C 是 K 的 JPEG 副本（只有封面有，同名的 .jpg，PV-08）；副本的引用一律問 REF(K)
   「K 在原處」＝清單 − 這次搬走 ＋ 這次搬回；「K 在 trash/」＝清單的 trash/ ＋ 這次搬走 − 這次搬回 − 這次永久刪除
   原圖的某一步失敗，兩邊都算還在
只在 --apply：寫一個 `prune-clock` 物件再 HEAD，它的 LastModified 是「儲存服務的現在」；和本機差超過 10 分鐘 → 拒絕
   沒加 --apply 時不寫任何東西，年齡用本機時鐘量
1. 搬回：trash/K 而 K 被引用 → HEAD K；沒有才 Get trash/K（長度要等於清單寫的）→ Put K（帶 Content-MD5）→ HEAD K 比大小 → 刪 trash/K
   K 已經在：不覆寫；大小和 trash/K 不同就算失敗（兩份有一份壞了，要人看）
   原圖全部做完才做副本：trash/C 而 K 被引用 → 同樣的步驟搬回；C 已經在就略過，大小不同不算失敗
2. 移入：原處的 K，沒被引用、現在 − LastModified ≥ 48 小時 → 再問一次 REF(K) → HEAD trash/K（已有而大小不同 → 失敗，不覆寫）
   → Get → Put trash/K → HEAD 比大小 → 刪 K → 再問一次 REF(K)，是就照第 1 步當場搬回
   數量超過原處圖片的 20% 且沒給 --max-move：這一步一張都不做，下一步也不做
   原圖全部做完才做副本：原處的 C，K 不在原處、沒被引用，而且（K 是這次搬走的，或 C 滿 48 小時）
   → 再問一次 REF(K) → Get → Put trash/C（那裡的舊副本蓋掉）→ HEAD 比大小 → 刪 C
   20% 擋下時副本也不搬；副本不算在 20% 與 --max-move 的 N 裡
3. 刪除：要有 --last-backup 的時間 T，而且沒被 20% 擋下。trash/K，K 在這次的清單裡不在原處、這次也沒搬過它
   → 重新 HEAD 取 M；現在 − M ≥ 30 天、M + 15 天 < T ≤ 現在、再問一次 REF(K) 為否 → 刪
   原圖全部做完才做副本：trash/C，K 不在原處也不在 trash/，C 在清單裡不在原處、這次也沒搬過它 → 同樣的條件才刪
失敗：任何一個物件處理失敗（HEAD、Get、Put、大小不符、刪除、刪除前重新 HEAD 沒給修改時間）記在報告的 failed、其餘照做，結束時非零
      向資料庫再問一次失敗就停止整次執行；再問用的是拿著鎖的那條連線，連線沒了就問不到
結束狀態：沒加 --apply 時超過 20% 仍是零；給了 --max-move 時報告仍會說超過了 20%
```

為什麼 `M + 15 天 < T`：14 天前的備份檔在新的備份成功之後才刪，T 比移入晚超過 14 天，移入之前的備份檔就都刪掉了。K 移走之後不能再用鍵欄位掛回去（掛上時的 HEAD 會找不到），所以移入之後的備份檔平常也不引用 K。
**還原資料庫是例外**：還原回來的資料可能引用已經在 `trash/` 的鍵；要是還沒有任何一次執行把它搬回，資料就又放掉它，這中間做的備份檔引用著一張在 `trash/` 裡已經放很久的圖片。所以還原資料庫之後，要先有一次成功的 `--apply`，再累積 15 天以上成功的備份，才可以傳 `--last-backup`；由主機腳本保證這件事（`deploy/prune-images.sh`，只有它傳 `--last-backup`；`restore.sh` 寫下 `prune-hold`，之後第一次成功的 `--apply` 記下時間）。腳本要 `backup.log` 在最後一次 `backup ok` 之後明白寫著清舊備份成功（不只是沒寫失敗），再列備份桶本身：那個備份檔在、沒有早它超過 14 天或時間在未來的備份檔，才傳 `--last-backup`。
已知限制（接受）：用 R2 時，`trash/` 的圖片在 30 天內仍可從公開網址讀到（自己存圖片時網站不轉送 `trash/`）；開著超過 48 小時的表單要重新上傳；手動另外留著的備份檔不受保護；R2 尚未實測（Content-MD5、覆寫時 LastModified 是否更新）；用自己的儲存時，儲存服務和主機是同一個時鐘，時鐘跳動時 10 分鐘的比對看不出來。

### A-16d 補做封面的 JPEG 副本

`admin make-previews [--apply]`（PV-10），在 API 容器裡手動執行，報告寫到標準錯誤；Go 的軟性記憶體上限設 128 MiB。

```
取和 A-16c 同一把 advisory lock；被占走 → 拒絕
先讀資料庫：group_buys 與 events 的 cover_image_key（任何狀態）、image_previews 的全部 file_id
再列出整個桶（列不完整就拒絕）。先讀後列：上傳是物件先存好、才寫列與回傳鍵，所以讀到的列與鍵，物件在清單裡
資料列：這個檔案 uuid 的原圖與副本在清單裡（含 trash/）都沒有 → DELETE（只在 --apply；沒加時只報數目）
封面鍵（去重複、是封面原圖的格式）：
   有列而且副本在原處 → 已經有了
   原圖不在原處 → missing（在 trash/ 的由 prune-images --apply 搬回後再跑）
   其他 → 要做
--apply，一次一張：Get 原圖 → 先看檔頭，長邊超過 1600 算失敗 → 做副本（同 A-16b）→ Put → HEAD 比大小 → 寫 image_previews
   Get 時原圖已經不在 → missing；其他失敗記下、繼續下一張
資料列的寫入與刪除用拿著鎖的那條連線；連線沒了就寫不進去
結束狀態：有任何失敗或拒絕 → 非零
```

中斷在 Put 之後、寫列之前：下次那張沒有列，重做並蓋掉副本。

### A-16e 連結預覽的標籤

`GET /preview/{kind}/{id}?p={商品}`（PV-01～06、PV-11），反向代理在送出分享得到的頁面之前問它。不經過登入攔截器，所以沒有呼叫者；照樣經過流量限制與安全標頭。

```
kind 不是 g（團購）、e（活動）→ 204
id 不是 36 字的 uuid → 204，不查資料庫
自己的期限 1.5 秒
照訪客讀：GetGroupBuy／GetEvent；NotFound、Unauthenticated → 204
其他錯誤（含超過期限）→ 紀錄寫路徑與錯誤，204
讀得到 → 204 加標頭 X-Buygo-Preview: base64(片段)
```

`p` 是商品連結 `/g/{id}/p/{那一段}` 裡的那一段：`site.conf` 在它是 uuid 的形狀時放進 `p`，否則 `p` 是空的，訪客自己的查詢字串不帶過去。`og:url` 是 `BUYGO_SITE_ORIGIN` 加 `/g/{id}` 或 `/e/{id}`（id 照收到的寫）；團購而且 `p` 是 36 字的 uuid 時再加 `/p/{p}`，不查商品；活動不看 `p`。

「沒有卡片」的回答就是這個沒有那個標頭、沒有本文的 204，每一種情況的狀態、標頭與本文相同。片段是七個 `meta`：`og:title`、`og:description`、`og:image`、`og:image:type`、`og:image:width`、`og:image:height`、`og:url`；通用卡片（`index.html` 自己的）沒有 `og:url`。值先清成一行再做 HTML 跳脫。文字與選圖照 PV-04、PV-06。

## A-17 錯誤的回報方式

- 用 Connect 的錯誤碼：輸入不合法 `InvalidArgument`；狀態不允許 `FailedPrecondition`；找不到或沒有權限看 `NotFound`；
  沒有權限做 `PermissionDenied`；未登入 `Unauthenticated`；併發衝突（影響列數為 0，或資料庫回報死結、序列化失敗）`Aborted`；數量或名額不足 `ResourceExhausted`。
- 錯誤另外帶一個細節訊息 `ErrorDetail`（定義在 `common.proto`）：`reason`（給程式判斷的固定字串，例如 `QUANTITY_EXCEEDED`、
  `PER_PERSON_LIMIT`、`BELOW_LOCKED`、`NOT_OPEN`、`NOT_MODIFIABLE`、`HAS_CONFIRMED_PAYMENT`、`HAS_CONFIRMED_SHARE`、`NOTICE_REQUIRED`、
  `PICKUP_REQUIRED`、`INVITE_UNUSABLE`、`BELOW_ATTENDED`、`DELETION_BLOCKED`、`SUSPENDED`、`CONFLICT`、`BUNDLE_SETTLED`、`BUNDLE_LIMIT`、`BUNDLE_OWNER`；完整清單在 `common.proto` 的 `ErrorDetail` 註解，要新增時兩邊一起加）、
  `spec_id` 或 `event_item_id`（相關時）、`bundle_id`（跟某一套有關時）、`remaining`（數量不足時還剩多少）、`bundles`（經營者寫套組時「看到的」不符的 `CONFLICT`：那幾套現在的樣子，BD-33；畫面要重新給他看，不要原樣重送）。
- 每個 `reason` 固定配一個錯誤碼，測試要同時斷言兩者：

| `reason` | Connect 錯誤碼 |
|---|---|
| `QUANTITY_EXCEEDED`、`PER_PERSON_LIMIT`、`BUNDLE_LIMIT` | `ResourceExhausted` |
| `NOT_OPEN`、`NOT_MODIFIABLE`、`HAS_CONFIRMED_PAYMENT`、`HAS_CONFIRMED_SHARE`、`BELOW_LOCKED`、`BELOW_ATTENDED`、`INVITE_UNUSABLE`、`DELETION_BLOCKED`、`BUNDLE_SETTLED`、`BUNDLE_OWNER` | `FailedPrecondition` |
| `NOTICE_REQUIRED`、`PICKUP_REQUIRED` | `InvalidArgument` |
| `SUSPENDED` | `PermissionDenied` |
| `CONFLICT` | `Aborted` |

  新增 `reason` 時四個地方一起加：這張表、上面的清單、`common.proto` 的 `ErrorDetail` 註解、`api/internal/domain/domainerr/reason.go`。
- 錯誤訊息本身用繁體中文、可以直接顯示給使用者；前端優先依 `reason` 顯示自己的文字。
- 資料庫回報的死結（`40P01`）或序列化失敗（`40001`）只在一個地方轉成 `Aborted` 加 `CONFLICT`、訊息「資料剛被別人改過，請重新整理後再試一次」：handler 的 `mapError`（`error.go`），它看錯誤鏈上有沒有帶這兩個 SQLSTATE 的錯誤（用 `SQLState()` 方法，不引入驅動套件），所以每一個寫入都涵蓋，包含沒有自己轉換的交易；儲存庫裡的 `txError` 照舊轉同樣的答案，只是不再是唯一的一道。轉換時記一行 `slog` 的 warn（不是 error，正常的重試不該叫人起床）。外鍵（`23503`）與唯一（`23505`）違反不在這裡轉，由預期它們的儲存庫自己處理。
- `Aborted` 的請求可以安全地重試一次。例外：`SetAttendance` 因為「我看到的已到數」不符而回的 `Aborted` 不要原樣重送（一定會再失敗），要先重新讀取再讓使用者決定（A-14b）。
- 沒有對應錯誤碼的非預期錯誤（資料庫失敗、約束名稱、`bigint out of range` 之類）一律回 `Internal`，訊息固定為「系統發生錯誤，請稍後再試」，不帶原本的文字；
  原因由 `interceptor.NewErrorLog` 以 `slog` 的 error 等級記一行，並附上 RPC 的名稱。前端自己決定 `Internal` 要顯示什麼，這句只給看網路回應的人。
- 使用者自己放棄的請求（`context.Canceled`）回 `Canceled`，逾時（`context.DeadlineExceeded`）回 `DeadlineExceeded`；這兩種不是錯誤，不寫進 error 記錄，訊息也是固定的句子。
- 沒有對應 `reason` 的輸入錯誤（同一個規格出現兩次、名額數小於 1、沒開多名額卻報兩個、缺聯絡方式、文字太長）只回 `InvalidArgument` 與訊息。

## A-18 給畫面用的提示欄位

回應裡這些布林值由後端算，前端不自己判斷。它們只是提示：真正的檢查仍在各個 RPC 裡。

| 欄位 | 為真的條件 |
|---|---|
| `Order.can_edit_items` | 團購實際開放中（成員自己還能用 `SaveMyOrder` 改數量） |
| `Order.can_cancel` | A-3c 的條件全部成立（只讀取、不加鎖地評估一次） |
| `Order.needs_pickup_choice` | `pickup_type` 為空，而且（團購的取貨時機是下單時，或這張訂單已有明細是國內抵達）。與 A-15 的「該選取貨方式」同一個條件，寫成同一個函式 |
| `Order.payment_timing_changed` | 團購的 `payment_timing_changed_at` 非空，而且晚於這張訂單的 `created_at`（成員下單之後主辦人改過收款時機） |
| `Registration.can_modify` | 活動實際開放中而且 `allow_modification` 為真（RG-08 的修改條件） |
| `Registration.can_cancel` | `can_modify` 為真、沒有任何已確認的付款紀錄（RG-10），而且沒有任何已到名額（AT-02） |
| `GroupBuy.can_manage`、`Event.can_manage` | 呼叫者是創建者、管理員或系統管理員 |
| `GroupBuy.is_creator`、`Event.is_creator` | 呼叫者是創建者或系統管理員 |

「要到超商系統填寫」不另設欄位：`Order.pickup_external_url` 非空、取貨方式是店到店、`pickup_external_done_at` 為空時，畫面就顯示這個提示。

管理端的摘要數字：
- `ManagerGroupBuy.pending_payment_count`：這個團購裡狀態是待確認的付款紀錄筆數。
- `ManagerGroupBuy.pending_proposal_count`、`GetSpecSummaryResponse.pending_proposal_count`：這個團購待審核的提出筆數（PX-36）。只在這兩個經營者的回應裡。
- `ManagerGroupBuy.deliverable_order_count`：至少有一筆明細是國內抵達的訂單數。
- `GetSpecSummaryResponse.buyer_count`：至少有一筆非失敗明細的訂單數；`pending_payment_count` 同上。
- `GetSpecSummary` 的 `rows` 列出這個團購**每一個**規格，包含還沒有人訂的（那一列 `quantities` 是空的），依商品排序、再依規格排序。

**管理端訂單列表（`ListGroupBuyOrders`）**
- 排序：訂單的建立時間舊到新、再依 ID。篩選、搜尋、分頁都用同一個排序。
- 篩選（`OrderFilter`）：`DELIVERABLE` 至少一筆明細是國內抵達；`NOT_FULLY_PAID` 付款狀態是尚未付款或部分付款；`NO_PICKUP_CHOSEN` `pickup_type` 為空；
  `STORE_SYSTEM_PENDING` 同 A-18「要到超商系統填寫」但不要求已有連結；`PAYMENT_PENDING` 至少一筆待確認的付款紀錄；`OVERPAID` 付款狀態是溢付（畫面上叫「應退」）。
- `filter_counts`：鍵是 `OrderFilter` 的數字，**`0`（`UNSPECIFIED`）就是「全部」**的筆數；六個篩選都一定有鍵（沒有符合的是 0）。
  這些數字是整個團購的筆數，**不受** `query` 與分頁影響（和報名名單的篩選數字相同）。
- `payment_totals`（PY-15）：整個團購的收款合計。和 `filter_counts` 在同一趟迴圈裡累加，在 `query`、篩選與分頁之前，用每張訂單那一趟已經算好的付款摘要（A-6）與已載入的付款紀錄，沒有另外的查詢；已封存的團購照樣回傳。
- `query` 除了顯示名稱與聯絡方式，也比對這張訂單每一筆付款紀錄（任何狀態）的帳號後五碼，部分相符就算（PY-16）。
- 出貨頁的「下一位」：用 `filter = DELIVERABLE` 依上面的排序取清單，取排在目前這張訂單之後的第一張（目前這張剛出完貨、已不在清單裡時也一樣比建立時間，再比 ID）；後面沒有了就繞回清單裡最早的另一張（2026-12-13 使用者決定）；
  出貨後先停在「已出貨給〈名字〉」的完成畫面，按「下一位」才換人；除了目前這位沒有別人有貨時寫「沒有其他有貨可出的人」，只剩「回訂單列表」。

## A-19 追蹤號碼（AddTrackingNumber、UpdateTrackingNumber、DeleteTrackingNumber，TN-01 到 TN-06）

號碼只是文字，不影響明細、金額與狀態；海外的屬於團購（只填 `group_buy_id`），國內的屬於一張訂單（只填 `order_id`，不指向團購列）；一列恰好一個擁有者。三個寫入走同一個 repository 函式 `WriteTrackingNumber`，一筆交易：

1. 找擁有者，不上鎖。新增：請求指定的團購或訂單，兩個只能有一個（契約上是 `oneof`）；都沒有就和沒給 ID 一樣 → `NotFound`，在交易外就擋掉。修改與刪除：用 `tracking_number_id` 讀這一列的 `group_buy_id`、`order_id`（其中恰好一個有值）；沒有這個 ID → `NotFound`，對誰都一樣（AZ-01）。請求裡沒有別的 ID，擁有者只由這個 ID 決定。
2. 鎖擁有者。國內：`SELECT group_buy_id FROM orders WHERE id = ? FOR UPDATE`（第 4 層），再讀團購（為了權限），**不鎖團購列，寫入的那一列也不指向團購列**：清掉 90 天資料（A-13b）與刪除自己（A-13c）都是先鎖團購列再鎖那個團購的訂單，如果這裡握著訂單列、寫入時外鍵又要對團購列拿鎖，兩邊就會互等（死結）；海外：團購列 `FOR UPDATE`（第 1 層，`lockGroupBuy`）。沒有這一列 → `NotFound`。
3. 鎖完才重新讀：擁有者現有的全部號碼，`created_at, id` 由舊到新。修改與刪除時，那一筆不在了（等鎖的時候被刪）→ `NotFound`。
4. 檢查權限。新增：`checkFulfillmentRead`（團購看不到 → `NotFound`，看得到但不是創建者、管理員或系統管理員 → `PermissionDenied`）。修改與刪除：追蹤號碼的 ID 是只有經營者看得到的資料（A-13「請求裡的 ID」第 5 點），不是創建者、管理員或系統管理員 → 一律 `NotFound`，團購公開也一樣。不檢查團購是否已封存（TN-06）。存取權杖與登入一樣用（只要求 `checkLogin`）。
5. 驗證（TN-02）：號碼與備註去掉前後空白，號碼 1 到 40 個字、備註最多 30 個字，數字是字元數（`utf8.RuneCountInString`），與資料表的 `length()` 一致 → 違反是 `InvalidArgument`。
6. 檢查上限（TN-03），只有新增：第 3 步讀到的筆數已是 20（海外）或 5（國內）→ `FailedPrecondition`。筆數在擁有者的鎖底下數，所以同時送進來的請求會排隊，只有第一個放得進去。
7. 寫入：`INSERT`（國內的 `group_buy_id` 寫 NULL），或 `UPDATE ... WHERE id = ? AND order_id = ?`（海外的是 `AND group_buy_id = ?`），或 `DELETE` 同樣的條件；影響的列數不是 1 → `Aborted` 帶 `CONFLICT`。
8. 重新讀擁有者全部的號碼，同一個順序，當作回應。

讀：

- 國內的號碼和付款、加減項一起在 `withPayments` 用一句 `order_id IN ?` 讀出來，所以每個回傳 `Order` 的 RPC 都帶著（OR-22）；列表讀取的查詢數不隨訂單數增加（OR-19）。
- 海外的號碼在 `GetSpecSummary` 的快照裡、權限檢查之後讀，只放在這個回應的 `overseas_tracking_numbers`；團購本身的資料（`GetGroupBuy` 等所有人讀得到的回應）不帶。

## A-20 通知：寄件匣、寄信排程與信箱確認

**寄件匣（`notifications`）**：要告訴某人一件事的寫入，在**同一筆交易**裡多寫一列；寄信是之後的事。列裡只有種類與 ID（沒有金額、個資、網址），寄的時候才讀現在的資料。

- 要寫哪些列由 service 在改資料之前決定（付款寫入是 `payment.Write.Notify`），repository 一個函式寫入：先依 `(kind, subject_id, user_id)` 去重並排序，ID 在 Go 裡產生（UUIDv7），一句 `INSERT … SELECT … FROM unnest(…)`。
- `ON CONFLICT (kind, subject_id, user_id) WHERE claimed_at IS NULL AND done_at IS NULL DO UPDATE SET not_before = notifications.not_before, created_at = excluded.created_at, context_id = excluded.context_id`。索引是 `NULLS NOT DISTINCT` 的部分唯一索引。撞到時 `created_at` 換新（「3 天沒寄出就放棄」從最近一次算起），`not_before` 不動（一直有新事件也不會把寄出往後推）；`context_id` 換成新的（訂單取消後重建，同一件事的那一列跟著指向現在這張）。
  **不可以改成 `DO NOTHING`**：`DO UPDATE` 會鎖住那一列到寫入的交易提交，寄信排程就拿不走它；`DO NOTHING` 的話，排程可以在交易提交前拿走、讀到改之前的資料，這次的改動就沒有人通知。
- `claimed_at` 一旦有值就永遠不清回 `NULL`（否則會撞上唯一索引）；放掉的認領靠時間過期。
- `notifications` 沒有任何外鍵（外鍵就是一把鎖），也是鎖順序的最後一層。一次鎖它好幾列的地方（寫結果、刪除自己、清除、放棄、轉移創建者時結束未寄的提醒）一律依 `id` 上鎖。
- 寄信沒開時不寫；寫入的人就是收件人時不寫（NT-16，所有種類都是）；現場報名沒有使用者，不寫。「要記什麼」在改動物件之前算好（寫入之後比較不出改前的樣子）。
  通知列 `not_before` = 現在 + 10 分鐘（確認信與「通知還沒付清的人」是立刻）。
- `payment_reported` 的限頻不在寫入時做（`not_before` 和其他自動通知一樣是現在 + 10 分鐘），在認領時做，見下面第 3 步。

寄信關掉後重新啟動（沒有設定寄信伺服器）：開著時記下、還沒寄出的列原樣留著，沒有排程在跑所以也不放棄；重新打開後的第一輪，建立超過 3 天的標成 `gave_up`，其餘照寄。

**種類、寫在哪裡、寄之前要成立什麼**（收件人的條件見下面第 4 步）：

| 種類 | 寫在哪裡（同一筆交易） | 寄之前要成立 |
|---|---|---|
| `confirm_email` | 要確認信 | 待確認的那一列還在、沒過期 |
| `payment_confirmed`、`payment_rejected` | 管理者確認或退回**成員自己回報的**付款（`recorded_by` 是訂單或報名的本人）；代記的不寫 | 紀錄還在、仍是收件人的、狀態還是通知說的那個。封存後照寄 |
| `amount_due` | 確定分攤、重新計價、加減項加／改／刪、管理者 `AdjustOrder`／`SetOrderPickup`／`AdjustRegistration`：比較寫入前後的應付，變高才寫 | 訂單或報名仍是收件人的；訂單：首頁的待辦有「補款」（`GroupBuy.Todos`）、不是草稿；報名：`Event.PayDue` > 0（封存的是 0）、活動不是草稿 |
| `amount_due_reminder` | 經營者按「通知還沒付清的人」（`RemindUnpaidGroupBuy`、`RemindUnpaidEvent`；同一個團購或活動 24 小時內不能再按，NT-19）：一筆交易裡鎖團購或活動列（`FOR NO KEY UPDATE`，兩次按下在這裡排隊）、讀它全部的訂單或報名、只留現在寄得到的人（帳號正常、信箱已確認、開關開著；一般讀取，不加鎖）、有人可通知才寫 `unpaid_reminded_at`、最後寫寄件匣 | 仍是收件人的、還有沒回報的差額、不是草稿、沒封存（收款時機不管） |
| `arrived` | 批次推進到 `arrived_domestic`（`AdvanceStatus`），和移動商品同一筆交易 | 訂單仍是收件人的、還有 `arrived_domestic` 的商品、團購沒封存 |
| `store_link` | 訂單適用的超商連結從沒有變成有：`SetOrderPickup`、`UpdateGroupBuy`（改動團購之前先記下哪些超商訂單還沒有連結） | 首頁會列這張訂單的「到超商系統填寫」（`GroupBuy.Todos`） |
| `manager_added` | 從常用名單加入（`AddManagersFromFavorites`、`AddEventManagersFromFavorites`），只有 `INSERT` 真的寫入的人 | 收件人仍是管理員或創建者、團購或活動沒封存（草稿照寄：管理者打得開） |
| `made_creator` | 轉讓（`TransferGroupBuy`、`TransferEvent`） | 收件人仍是創建者、沒封存（草稿照寄） |
| `payment_reported` | 成員新回報付款（`AddMyPayment`、`AddMyRegistrationPayment`），一次寫入創建者與管理員的列（限頻見第 3 步） | 收件人仍是管理員或創建者、還有 `pending` 的付款（不看草稿、是否封存） |
| `deadline_soon` | 截止的掃描（NT-28、NT-29），收件人是同一創建者其他團購（活動）的成員 | 仍實際開放、`visibility = everyone`、截止時間等於 `deadline_reminded_for`、收件人仍符合 NT-29 的條件、快截止開關開著；轉移創建者時（同一個交易）未結束的列記 `skipped` |
| `proposal_accepted` | `AcceptProposal`，給提出的人（審核自己的不寫）；不另外寫 `amount_due`（NT-17 的例外）。`context_id` 是訂單、`subject_id` 是提出 | 提出還在、是收件人的、狀態是已接受、沒有 `cancelled`（PX-17）、訂單還在、團購不是草稿也沒封存；首頁列「補款」時信裡多一行應補金額 |
| `bundle_settled` | 結算出歸來的子項目（定時工作、`ensureSettled`、`UpdateGroupBuyStatus` 的截止與封存、`AdvanceBundles` 提前下單），給主人（自己做的不寫；前兩個沒有做事的人）。`context_id` 是主人的訂單、`subject_id` 是那一套 | 那一套還在、主人是收件人、已結算、沒失敗、團購不是草稿也沒封存、歸給他的大於 0 |
| `bundle_owner` | `OpenBundle`（新開的那一次）、`ChangeBundleOwner`，給新主人（自己指定自己不寫）。`context_id` 是新主人的訂單、`subject_id` 是那一套 | 那一套還在、主人是收件人、沒失敗、團購不是草稿也沒封存 |
| `proposal_rejected` | `RejectProposal`，給提出的人（審核自己的不寫）。`context_id` 是團購、`subject_id` 是提出 | 提出還在、是收件人的、狀態是已拒絕、團購不是草稿也沒封存 |

**寄信排程**（每分鐘一次，拿一封寄一封；一輪開始 50 秒後不再認領下一封，已經在寄的那封寄完，一封的對話最多 60 秒，所以一輪最久約 110 秒）：

1. 放棄：建立超過 3 天、沒寄完也沒人正在寄的列，**不分種類**標成 `gave_up`，印一行帶封數的警告。
2. 先看今天還有哪些種類的額度（見下），沒有額度的種類不認領。
3. 認領一封，一句話、自己提交：
   ```sql
   WITH head AS MATERIALIZED (
     SELECT id, user_id, context_id FROM notifications
     WHERE done_at IS NULL AND (claimed_at IS NULL OR claimed_at < :now - 5m) AND not_before <= :now AND kind = ANY(:kinds)
       AND NOT <這一列被擋下，見下>
     ORDER BY <確認信先於訂單與管理，再先於快截止>, not_before, id LIMIT 1 FOR UPDATE SKIP LOCKED),
   letter AS MATERIALIZED (
     SELECT n.id FROM notifications n JOIN head h ON n.context_id = h.context_id AND n.user_id = h.user_id
     WHERE n.done_at IS NULL AND (n.claimed_at IS NULL OR n.claimed_at < :now - 5m)
     AND NOT <這一列被擋下，見下>
     AND <和 head 同一類：確認信、訂單與管理、快截止> FOR UPDATE OF n SKIP LOCKED)
   UPDATE notifications SET claimed_at = :now, attempts = attempts + 1 WHERE id IN (SELECT id FROM letter) RETURNING …;
   ```
   限頻只用在 `payment_reported`（NT-24），只問兩件事：同一個鍵（收件人、團購或活動）6 小時內寄出過或正在寄嗎；這一列認領過嗎。**不從 `not_before` 推斷一列為什麼在等**（沒到期、退避中、搭別的信又被放回的列，欄位長得一樣）。
   1. 被擋下：另一列同鍵的 `payment_reported` 是 `sent` 而且 `done_at` 在 6 小時內，或正被認領中（`claimed_at` 不到 5 分鐘、還沒結束）。擋下的列不當 head，也不被同一團購的別的信帶走，那封信照寄。
   2. 從沒認領過（`claimed_at` 空）的回報不當 head，只要同一收件人、同一團購或活動有任何一列「訂單與管理」類的列認領過而且還沒結束；它等那一列重試時一起走。
   3. 認領過的回報和別的列一樣重試。
   4. 其他情況，一封信帶走那一組**全部**沒結束、沒人認領中的列，不管 `not_before` 到了沒。
   5. `skipped`、`gave_up` 不擋。
   所以 6 小時從寄出成功（標成 `sent`）那一刻算；交出內容後沒有回應的信不起算，它照重試走（NT-24 的限制 (b)、(c)）。新回報不會讓任何重試提早；兩個程序同一瞬間認領仍可能各寄一封。
同一封信裡的 `bundle_settled` 與 `bundle_owner`（同一張訂單）不是一列一行：先一起重查，成立的列都算寄出，合成一段，放在第一個成立的列的位置；個數與金額一起算（BD-47）。號碼是每項商品各自從 1 開始的，兩套的兩句話可能一字不差，逐列寫會被「同一句話只寫一次」吃掉一句。

4. 一封信只有一類（額度、開關、關閉連結都跟著類別走）；同一個（種類、對象）只寫一行，那幾列一起結束。組一封信的付款、訂單、報名、活動與團購在一個 `REPEATABLE READ` 唯讀交易裡讀；訂單與報名一封信只讀一次（付款、經營中的團購或活動、待確認筆數每次用到就讀，仍在同一個快照）；收件人與寫 token 在交易外。只認領這個版本認得的種類：退回舊版時，較新版本寫的列不認領、不算次數、不擋別的信，升回新版後照寄，或在建立 3 天後放棄、再 30 天後清除。寄之前重讀收件人與事情現在的狀態：收件人沒刪除、沒停權；通知信還要信箱非空且確認過、開關開著；付款紀錄還在、仍是那個人的、狀態還是通知說的那個。不成立的列標 `skipped`，一封裡一列一行，全部不成立就不寄。確認信寄到待確認的信箱（要還沒過期、同一地址 24 小時內不到 3 封、同一位要求者不到 5 封）。
5. 連線之前先寫一列 `mail_sends` 佔額度（時間、類別、地址的 SHA-256，確認信另記要求者的），再連線；一次對話最多 60 秒。**沒把信的內容交出去就結束的（連不上、TLS、登入失敗、任何一步的 4xx／5xx 拒絕），把那一列刪掉**；交出去之後（對方收下，或沒有回應）留著。程式中途當掉也留著。所以斷線期間的嘗試不佔任何額度。
6. 寫結果時一律帶 `claimed_at = <我認領的時間>`，用不受關機取消的 context（5 秒）。寫不到（列已被別人重新認領）就算了。所以最壞是同一封寄兩次（`Message-ID` 相同：取那封信裡最小的列 ID），不會漏寄。

| 失敗 | 做什麼 |
|---|---|
| 連不上、TLS、STARTTLS、登入失敗（非開發環境的伺服器不提供登入也算）、寄件人被 5xx 拒絕、內容交出去之前斷線 | 不算次數，這一輪結束 |
| 內容交出去之前或之後的 4xx | 不算次數，往後延，繼續下一封；同一輪連續 3 封這樣就停 |
| 收件地址被 5xx 拒絕（RCPT） | 算一次，往後延，第 5 次 `gave_up`（服務商拒收整個帳號時也是這種回應）；同一輪連續 3 封這樣就停 |
| 信本身被 5xx 拒絕（DATA）或寫不出來 | 算一次，往後延，繼續下一封，第 5 次 `gave_up` |
| 內容交出去之後沒有回應或斷線（對方可能已經收下） | 算一次，往後延，繼續下一封，第 5 次 `gave_up` |
| 組信出錯 | 算一次，往後延，繼續下一封，第 5 次 `gave_up`；關機造成的不算 |
| 建立超過 3 天 | `gave_up`，每輪一行帶封數的警告 |

「算一次」是保留認領時加的 `attempts`，「不算」是減回去。「往後延」是 `not_before` 依序加 5 分、15 分、1 小時，之後每次 3 小時（延過幾次記在 `deferrals`）。紀錄只寫 SMTP 的回應碼，不寫對方回的文字（裡面可能帶地址或密碼）。

**每日額度**（`BUYGO_MAIL_DAILY_LIMIT`，0 是不限）：數 `mail_sends` 過去 24 小時的列（也就是對方可能收到的信）。保留給確認信的量 = 額度的一成（無條件進位，至少 5）。訂單與管理的信：總數 < 額度 − 保留量；確認信：總數 < 額度且確認信數 < 額度的一半（沒設額度時 24 小時 100 封）；快截止（之後的階段）：再加上它自己不超過一半。

**信的內容**：UTF-8 純文字；主旨帶團購或活動的名稱（換行與控制字元換成空白、雙向文字控制字元拿掉，MIME 編碼）；一件事一行加回網站的連結；可以寫收件人自己的金額（`NT$1,200`），不寫地址、電話、帳號與任何人的名稱。通知信末有關掉這一類的連結（`/notifications/off/<token>/<class>`），`https` 時另加 `List-Unsubscribe`；每封都有 `Auto-Submitted: auto-generated`。確認信沒有這個連結，也不帶任何人打的字。

**信箱確認**（`email_changes`，一人一列，48 小時有效）：

- 要確認信（`RequestEmailConfirmation`，要用 session）：交易裡先鎖本人的 `users` 列（`FOR NO KEY UPDATE`、`deleted_at IS NULL`），再 `email_changes`，最後寫寄件匣。空字串＝重寄給待確認的地址，沒有就寄給目前還沒確認的。
  限制（要的時候與寄的時候都檢查）：同一人 2 分鐘一次；同一地址 24 小時 3 封，地址先轉小寫、去掉 `+` 到 `@` 之前的部分（`name+任意字@…` 是同一個信箱）；同一位要求者 24 小時 5 封：每一封寄出時，記下要求的人**當時每一個登入方式** `provider:subject` 與他本人 ID（`user:<id>`）的 SHA-256（`mail_sends.requester_hashes`）；要確認時，數 24 小時內和他**現在任何一個**有交集的封數。所以刪除自己再用任一個登入方式回來照算，多連結一個登入方式、解除原本那個也照算（ID 沒變）。
  **已知的代價**：有心人可以替別人的信箱把當天的 3 封用完，那個信箱的主人 24 小時內要不到確認信。這是不讓本站被拿來轟炸信箱的代價。
 地址：單一位址、最多 254 字、只收 ASCII（不收 `xn--`）、沒有空白、換行與控制字元；網域要有一個點、最後一段只能是英文字母，不收 `.localhost`、`.local`、`.localdomain`、`.internal`、`.invalid`（規則全文見 NT-10）。
  換地址一定換 token；同一個地址沿用 token、只延期限（已寄出的信繼續有用）。
- 確認（`ConfirmEmail`，要登入且是本人）：先鎖 `users` 列，再依 token 與本人鎖 `email_changes` 列、重查期限，寫 `users.email` 與 `email_confirmed_at`，刪那一列。不是本人、過期、查無一律 `NotFound`。確認前信還是寄到舊的（確認過的）地址。
- 新使用者：Discord、Google 給的信箱（只給驗證過的）建立時就算確認；LINE 的要確認。
- 改開關（`UpdateNotificationSettings`，要用 session）：只改請求裡帶的那一個，開著的舊分頁才不會把信末連結剛關掉的那一個又打開。
- `users.unsubscribe_token` 在第一次寄通知信時寫入（`coalesce`），之後不變。

**Discord 頻道**（`BUYGO_DISCORD_WEBHOOKS=true` 時才有；NT-25 到 NT-27）：

- 網址存在 `group_buys`／`events` 的 `discord_webhook_url`，網址由 `discord_repo.go` 的語句存入與讀出，`account_repo.go`、`archive_clear.go`、`notification_outbox.go` 的語句把這一欄清成 `NULL` 或只看它是不是 `NULL`；不進 GORM 模型與領域物件；帶網址的語句不寫進資料庫紀錄（`info` 等級與慢查詢會把值印出來）。
- 記列：`user_id` 空、`context_id` 與 `subject_id` 都是團購或活動。寫寄件匣的那一句 `INSERT` 自己用 `EXISTS` 篩掉沒有網址或已標失效的（不上鎖的讀取）。手動截止已過期的，在改狀態的交易裡 `UPDATE … SET deadline_closed_posted_for = deadline WHERE … IS DISTINCT FROM deadline`，沒改到就不記。
- 發送的迴圈每分鐘一次，和寄信的迴圈互不等待；一次一句話認領一則（`FOR UPDATE SKIP LOCKED`、5 分鐘租約），不合併，沒有每日額度。先放棄建立超過 3 天的列（和寄信相同，不分種類）。
- 送之前重讀團購或活動；送出用自己的 `http.Client`（不跟隨轉址、10 秒、回應讀 64 KiB），內容帶 `allowed_mentions: {"parse": []}`。結果依 NT-27 寫回；`gave_up` 之前先 `UPDATE … SET discord_webhook_failed_at WHERE id = ? AND discord_webhook_url = <剛才用的>`。
- 錯誤與紀錄只有團購或活動的 id、種類與狀態碼。
- 試發（NT-32）不經過寄件匣。依序：登入與權杖、網站有開、不上鎖讀團購或活動查權限與封存、用迴圈那一句讀網址與失效標記、拿間隔的次數（`memory.NewRateLimiter(0.1, 1, …)`，以 id 為鍵，記在各個行程的記憶體）、送出。送出時沒有開著的交易或資料列鎖。成功不寫任何東西；被拒絕寫失效標記（`WHERE … discord_webhook_url = <剛才用的>`），再讀一次網址，已經不是剛才用的（或那一列不在了）就回 `FailedPrecondition`「網址剛換過，請再試發一次」；要求晚點、403、5xx 或沒有回應不寫任何東西。送完重讀一次團購或活動當回應。

**截止的掃描**（NT-28）：每分鐘先不上鎖找出候選（走 `(status, 截止時間)` 的索引），一個一個各開交易：
`SELECT … WHERE id = ? AND <同樣的條件> FOR NO KEY UPDATE SKIP LOCKED`，拿不到就下一分鐘再來；寫下標記、再把要記的列寫進寄件匣（最後一層鎖）。兩個程序同時掃，每個截止時間只有一個做到。
「快截止」的頻道列在同一筆交易裡先不上鎖查寄件匣：同一個團購或活動 1 小時內記過 `discord_opened`，或 24 小時內記過 `discord_deadline_soon` 而且那一列還沒結束或結果是 `sent`，就不記（標記照寫）。

**清除**：刪除自己時（A-13c）在同一筆交易刪 `email_changes`，清 `email_confirmed_at`、`unsubscribe_token`、兩個開關設 `false`，最後刪自己的 `notifications`（先依 `id` 鎖）；`mail_sends` 不動（它不指向任何人，上限才不會被刪除重置）。
停權不清資料，寄的時候擋掉（停權期間的事標 `skipped`，不補寄）。每日清除：結束 30 天的 `notifications`（依 `id` `FOR UPDATE SKIP LOCKED`）、過期的 `email_changes`、48 小時前的 `mail_sends`。
從備份還原時，`deploy/restore.sh` 匯入後、API 啟動前，把所有沒結束的列標成 `skipped`。

## A-21 代購的提出（ProposeProduct、UpdateMyProposal、WithdrawMyProposal、兩個清單，PX-02 到 PX-07、PX-22）

```
ProposeProduct：
  團購 FOR SHARE → 讀團購；看不到 → NotFound；不是實際開放中 → NOT_OPEN；開關沒開 → FailedPrecondition；才回報欄位與聯絡方式的錯誤（PX-03）
  讀他在這個團購的訂單的聯絡方式與同意時間（不鎖）
  INSERT INTO proposers ... ON CONFLICT DO NOTHING      # 用這次帶的聯絡方式，沒帶用訂單的；兩個都沒有就不寫
  SELECT ... FROM proposers ... FOR UPDATE              # 同一人的提出在這裡排隊
  使用者已刪除 → Unauthenticated；沒有這一列 → InvalidArgument（沒有聯絡方式）
  注意事項（PX-04）→ 在鎖底下數總筆數（PX-06）與待審核筆數（PX-05）
  聯絡方式或同意時間有變才 UPDATE proposers
  INSERT INTO proposals（version 1、source_currency = 團購現在的）
```

- **上限怎麼排隊**：同一人同一團的提出都要拿到他那一列 `proposers` 的 `FOR UPDATE` 才數筆數；READ COMMITTED 下鎖到手之後的查詢看得到前一筆提交的提出，所以同時送出不會超過上限。第一次提出時那一列由 `ON CONFLICT` 建立，後到的同一人在唯一鍵上等前一筆提交。
- 提出被拒絕（任何錯誤）時整筆回滾，不留 `proposers` 列。
- **修改、撤回**：讀提出指著哪個團購（不鎖）→ 團購 `FOR SHARE` → 提出 `FOR UPDATE` → 依序檢查：是不是本人（經營者 `PermissionDenied`，其他人 `NotFound`）→ 團購狀態（修改要實際開放中；撤回只擋已封存）→ 只限待審核 → 欄位。修改是 `UPDATE ... WHERE status = 'pending' AND version = 讀到的`，撤回是 `DELETE ... WHERE status = 'pending'`，影響列數不是 1 就 `CONFLICT`。不鎖 `proposers`：兩者只會讓待審核變少或不變。撤回不刪 `proposers` 列（90 天清除處理，A-13b）。
- 提出不寫 `orders` 與 `order_items`，不鎖規格列。
- `ListMyProposals`：自己的，新的在前（照 PG-01 分頁；一人最多 100 筆）；團購看不到是 `NotFound`，封存的有訂單才讀得到（GB-06）。`has_contact` = 有 `proposers` 列或訂單；`notice_agreed` = 兩者任一有同意時間。
- `ListProposals`：經營者；待審核在前（先提的在前），其餘依處理時間新的在前；`pending_count` 不受篩選影響。

## A-22 代購的審核（AcceptProposal、RejectProposal、ConvertProposedProduct，PX-08 到 PX-15、PX-17、PX-32、PX-33）

```
AcceptProposal（自己一筆交易：規格還不存在，不套用下單的寫入）：
  （交易外）圖片鍵是審核的人上傳的商品圖
  讀提出指著哪個團購（不鎖）；沒有 → NotFound
  1   group_buys FOR SHARE；讀團購
  1a  proposals FOR UPDATE；不見了 → NotFound
      依序檢查：看不到團購 → NotFound；不是經營者（提出者本人 PermissionDenied，其他人 NotFound）→ 草稿或已封存 → 只限待審核 → version（CONFLICT）
      讀 proposers（不鎖）
  7   users FOR KEY SHARE：提出者與審核的人，依 ID（同一人只鎖一次）
      提出者已刪除 → NotFound；審核的人已刪除 → Unauthenticated
      讀提出者的 suspended_at                        # 拿到鎖之後才讀
  4   有 proposers 列才 INSERT INTO orders ... ON CONFLICT (group_buy_id, user_id) DO NOTHING
      SELECT ... FROM orders ... FOR UPDATE          # 選到 0 列：有 proposers 列（訂單剛被取消）→ CONFLICT；沒有 proposers 列 → FailedPrecondition；都整筆回滾
      新訂單而且提出者停權 → FailedPrecondition
      重讀團購與訂單
      組商品與規格（先設 proposed_by 再算價與代購費）、檢查欄位與價格上限、加進讀到的團購
      照下單算單價與每件代購費、檢查 OR-21（含代購費）
      INSERT products、product_specs
  5   INSERT order_items；UPDATE orders
  1a  UPDATE proposals ... WHERE id = ? AND status = 'pending'（影響 1 列）
  9   notifications：`proposal_accepted`（最後；不記 `amount_due`，PX-35）
```

- **為什麼先拿兩列 `users`**：接受碰兩個人，照外鍵自然的順序會先拿提出者、最後的 `decided_by` 才拿審核的人；同時改這兩人角色或停權的交易依 ID 用 `FOR UPDATE`，審核的人 ID 較小時就會死結。`KEY SHARE` 只和 `FOR UPDATE` 相斥，而拿了 `users` 的 `FOR UPDATE` 之後，沒有一種交易會去等接受握著的列。
- 新商品要加進讀到的團購：金額檢查、通知與回應的訂單都用這一份。
- 同時接受兩次：第二個在提出的列上等，醒來看到已接受，還沒碰訂單。提出的人同時修改、撤回：誰先拿到提出的列誰先。
- 提出的人同時取消整張訂單：接受等到訂單被刪 → `CONFLICT`；取消等到接受提交後，看到多了一項沒鎖住的規格 → 取消回 `CONFLICT`（A-3c 原本的規則）。
- 提出的人同時在下第一張訂單：兩邊都是 `ON CONFLICT DO NOTHING` 再 `FOR UPDATE`，不會有兩張。
- `RejectProposal`：團購 `FOR SHARE` → 提出 `FOR UPDATE` → 同上的檢查 → 原因最多 200 字 → 審核的人 `FOR KEY SHARE` → `UPDATE ... WHERE status = 'pending'` → 通知 `proposal_rejected`（最後）。
- `ConvertProposedProduct`：團購 **`FOR UPDATE`** → 檢查（PX-21、已封存、已經是上架商品）→ 這項商品的規格 `FOR UPDATE`（依 ID）→ 有它明細的訂單 `FOR UPDATE`（依 ID）→ `proposed_by` 清成 NULL、`sort_order` = 上架商品的最大值加 1 → 這項商品規格的 `proxy_fee_final` 清 0、`vip_proxy_fee_final` 清 NULL → 它明細的 `unit_fee` 清 0（PX-32；先拿到規格鎖，之後沒有儲存能再寫進舊的代購費）。用 `FOR UPDATE` 是因為下單鎖規格時不鎖 `products`：只握 `FOR SHARE` 的話，等規格列的下單醒來仍照舊的 `proposed_by` 判斷。
- 提出的 `cancelled`、`converted` 不存欄位，讀的時候算：已接受而提出者在這個團購的訂單沒有那項商品的明細（PX-17）；已接受而那項商品的 `proposed_by` 是 NULL（PX-33）。

## A-23 套組的一套（ListBundles、CancelMyBundle、OpenBundle，BD-12、BD-21、BD-43 到 BD-46）

三個寫入都走 `SaveMyOrder` 那一套鎖（團購 `FOR SHARE` → 這項商品的全部規格依 ID `FOR UPDATE` → 那個人的訂單 `FOR UPDATE`），鎖完重讀團購與那一套。

```
CancelMyBundle(bundle_id)
  那一套查到商品與團購；不是主人 → 看不到團購 NotFound，看得到 PermissionDenied
  團購實際沒有開放 → NOT_OPEN
  鎖；重讀那一套：不見了 → NotFound；主人不是我 → CONFLICT；失敗 → FailedPrecondition；已結算 → BUNDLE_SETTLED
  別人在那一套有非失敗明細 → BUNDLE_OWNER
  刪我在那一套的 unordered 明細（列數要對）→ DELETE 那一套 WHERE owner_id 是我、沒結算、沒失敗（要剛好 1 列）
  訂單沒有任何明細、也不是別套的主人 → 先過 OR-12 的條件（不符整筆不寫），再刪訂單

OpenBundle(id, product_id, user_id, contact?)
  商品查到團購；canManage（AZ-01）；不是實際開放中 → NOT_OPEN；使用者不存在 → NotFound
  鎖；有帶聯絡方式就 INSERT 訂單 ON CONFLICT DO NOTHING；沒有訂單 → InvalidArgument
  鎖到之後讀使用者：已刪除 → NotFound；停權 → FailedPrecondition。不是套組 → InvalidArgument
  id 已存在：同一個主人、同一項商品 → 回那一套；否則 CONFLICT
  滿了 → BUNDLE_LIMIT；INSERT bundles（self_opened = false）；沒有明細
  最壞情況的金額上限（BD-14）
```

`ListBundles`：登入、讀得到團購（封存的只剩經營者與有訂單的人），依商品順序、第幾套排序後分頁；這一頁的訂單與名稱用固定次數的查詢讀。使用者 ID、訂單、明細、狀態、單價只填給經營者，主人的三個金額只填給主人與經營者，沒填的欄位不在回應裡。

### 經營者的寫入（BD-28、BD-32、BD-33、BD-36）

```
先不用鎖讀團購：看不到 NotFound、看得到不歸他管 PermissionDenied、封存 FailedPrecondition；欄位；請求的套都屬於這個團購，否則 NotFound
團購實際沒有開放而且有沒結算的套 → 另開一筆交易照 settleAll 結算（BD-28）
一筆交易：
1. 團購 FOR SHARE
2. 相關商品的全部規格，一次、依 ID FOR UPDATE
3. 重讀團購：權限與封存再查一次；那一套不見了 → NotFound；失敗 → FailedPrecondition；沒結算而團購實際沒有開放 → CONFLICT
4. 這些套的主人、與明細落在這些套裡的訂單，一次、依 ID FOR UPDATE

AdvanceBundles
5. 從未下單出發：鎖到訂單之後再讀團購（價格、VIP），每一套算出現在的 BundleSeen 和請求帶的比（主人、各子項目個數、金額）；
   任何一套不同 → CONFLICT 帶全部不同的套
6. 沒結算的套 settleOnly（at = now）；回來的套要和要求的完全一樣，否則 CONFLICT
7. 每一套（與選到的每個子項目）在 from 要有明細；UPDATE order_items SET status = to WHERE id IN (…) AND status = from，列數要對
8. 從未下單出發：UPDATE bundles SET ordered_at = now WHERE … AND ordered_at IS NULL AND failed_at IS NULL AND settled_at IS NOT NULL，列數要對
9. 通知最後寫一次：第 6 步歸來的 `bundle_settled` 和 `arrived` 同一句
```

```
FailBundle（BD-38）
5. 這些訂單改用 FOR KEY SHARE（不改訂單列；和交付、確認分攤的 FOR UPDATE 互擋）
6. 有已交付的明細 → FailedPrecondition；之後才讀有沒有已確認的分攤，有而請求沒帶 expected_confirmed_share → CONFLICT
7. UPDATE order_items SET status = 'failed' WHERE id IN (…) AND status NOT IN ('failed','delivered')，列數要對；
   UPDATE bundles SET failed_at = now WHERE id = ? AND failed_at IS NULL，一列

ChangeBundleOwner（BD-23、BD-24）
3'. 重讀之後：失敗、已下單 → FailedPrecondition；主人或「結算了沒有」和看到的不同 → CONFLICT
4'. 帶了聯絡方式就先 INSERT 新主人的訂單 … ON CONFLICT DO NOTHING，再用一個敘述依 ID FOR UPDATE 鎖新舊主人的訂單
    （插入一定在鎖既有的列之前，兩個換主人同時跑不會互等）。
    鎖到之後新主人已刪除自己 → NotFound：插入等著他的 `users` 列時刪除可能剛提交
5. 新主人的上限（BD-14）；已結算的比歸來的個數、金額與 expected_receiver_amount；讀有沒有已確定的分攤
6. 已結算：UPDATE order_items SET order_id = 新, unit_price = … WHERE id = ? AND order_id = 舊 AND bundle_fallback
   AND status = 'unordered' AND quantity = 讀到的，各一列；兩張訂單的 updated_at
7. UPDATE bundles SET owner_id = 新, self_opened = false WHERE id = ? AND owner_id = 舊 AND ordered_at IS NULL
   AND failed_at IS NULL，一列
8. `bundle_owner` 最後寫

MoveBundleItem（BD-39）：第 2 步鎖的是那一項商品的全部規格
3'. 重讀之後：沒結算（開放中 → FailedPrecondition，否則 CONFLICT）、已下單、失敗；主人不是看到的 → CONFLICT
4'. 對方沒有訂單就先 INSERT，再依 ID 一次鎖原持有人、對方、主人的訂單；鎖到之後對方已刪除自己 → NotFound（同上）
5. 讀那筆明細：不在、持有人或數量和看到的不同 → CONFLICT；之後是狀態、對象、數量、上限、分攤與兩邊金額
6. 原明細減掉或刪除（WHERE … AND status = 'unordered' AND quantity = 讀到的，一列）、INSERT 一筆給對方；兩張訂單的 updated_at
7. 對方應付變高的 amount_due 最後寫
```

PreviewBundleChange 是一個唯讀快照，呼叫同一批 domain 函式，不鎖、不寫、不替人結算。

訂單只分一批鎖：先鎖主人、再鎖認領者，會和只鎖訂單的 `ConfirmCostShare` 互等。結算時間與 `ordered_at` 在同一筆交易裡寫，所以開放中結算的套不會被之後的儲存收回；`ordered_at` 不清掉。

### 結算（BD-25、BD-26、BD-29、BD-30）

`settle`：呼叫的人已經握著團購列、決定要結算。兩個入口：`settleAll`（全部該結算的）與 `settleOnly`（只限給的那幾套；空清單什麼都不做，ID 不分大小寫）；都回實際結算了哪幾套，呼叫的人用來和要求的比對（已結算、已失敗的不在裡面）。

`settle` 自己只鎖商品的規格與主人的訂單。呼叫的交易之後還要碰別人的訂單時（推進套組要搬認領者的明細），必須先一次依 ID 鎖好全部規格，再一次依 ID `FOR UPDATE` 鎖好它會碰的全部訂單（主人、認領者、新主人），然後才呼叫 `settle`：否則訂單分兩批拿，會和只鎖訂單、不鎖規格的 `ConfirmCostShare` 互等。

```
1. 找有「活著（沒失敗）、沒結算」的套（有指定就只看指定的）的商品；沒有就結束，什麼都不寫
2. 鎖那些商品的全部規格，一次、依 ID FOR UPDATE；鎖到之後多出規格 → CONFLICT
3. 重讀團購：仍活著、仍沒結算的套才留下（別的結算可能剛做完）
4. 鎖主人們的訂單，一次、依 ID FOR UPDATE；少了任何一張 → 錯誤、整筆回滾
5. 每套每個子項目：沒人認領 = 每套幾個 − 非失敗數量；小於 0 → 錯誤、整筆回滾
   大於 0 的插入一筆（全部收齊後每 500 筆一批寫入）：主人的訂單、unordered、歸來的、unit_price = 現在的價格（VIP 用 VIP 價；整單結算是空的）、
   unit_fee = 0、ordered_at = max(at, 那一套開的時間)
6. UPDATE bundles SET settled_at = now WHERE id IN (…) AND settled_at IS NULL AND failed_at IS NULL，列數要等於套數
7. 多了明細的訂單 updated_at = now
```

結算的三個入口在同一筆交易的最後寫 `bundle_settled`（寄信有開、歸來的大於 0 才有列）：`SettleDue` 的交易自己寫；`UpdateGroupBuyStatus` 的和頻道訊息合成一句寫；`AdvanceBundles` 的和 `arrived` 合成一句寫。

第 2 到 6 步讓做幾次、幾個程式同時做都只有一次。不檢查金額上限、每人限購、主人停權（BD-30）。

定時工作（每分鐘，每一份 API 都跑）：

```
找出有「活著、沒結算」的套，而且狀態是已截止、已封存，或開放中但 deadline <= now 的團購（沒有時間窗）
每個團購各一筆交易：FOR SHARE 鎖團購 → 用這次讀到的狀態與截止時間再判斷一次（剛重新開放就離開）
  → settleAll(at = 狀態是開放中 ? 截止時間 : now)
一個失敗：記 log、做下一個，下一分鐘再試
```

手動截止與封存（BD-27）：`UpdateGroupBuyStatus` 握著團購列 `FOR UPDATE`，所有檢查過了之後呼叫 `settleAll(at = 截止時間已過 ? 截止時間 : now)`，和改狀態同一筆交易。

重新開放（BD-34）：`UpdateGroupBuyStatus` 改成開放中（草稿出發的除外），或 `UpdateGroupBuy` 這次改了截止時間（和存著的不同，或清掉）而且存完是實際開放中（另一台時鐘較快的機器可能已經照舊的截止時間結算了；截止時間沒變的儲存不收回），在同一筆交易裡收回：

```
1. 找「已結算、沒下單、沒失敗、主人沒刪帳號」的套；沒有就結束
2. 鎖那些商品的全部規格（依 ID FOR UPDATE），重讀那些套，再鎖主人們的訂單（依 ID）
3. 刪掉那些套歸來的、未下單的明細（刪到的數量要等於事先數到的，否則 CONFLICT）；settled_at = NULL；訂單 updated_at = now
```

`UpdateGroupBuy` 寫完價格才收回，是第二批規格鎖；它握著團購列 `FOR UPDATE`，鎖規格的其他交易都要先拿團購列，所以不會互等。

`FOR SHARE` 就夠：只有改狀態與改截止時間會改變「該不該結算」，兩者都拿 `FOR UPDATE`；兩個結算在規格列排隊。同一筆交易裡不可以把它升成 `FOR UPDATE`。
