# 領域規則目錄

> 每條領域規則一張表：編號、內容、測試名稱。
> 這份、[algorithms.md](algorithms.md)、[frontend.md](frontend.md)、[decisions.md](decisions.md)、[schema.sql](schema.sql) 加上 `proto/buygo/v1/`（API 契約）就是準則；規則改了，同一個提交裡改這份文件。
> 需要步驟的規則（分配、分攤、計價、併發）在 [algorithms.md](algorithms.md) 有逐步做法，表中以「→ A-n」指過去。
> 用語依 [GLOSSARY.md](../GLOSSARY.md)。

## 怎麼用

- 每條規則至少一個後端測試，**測試函式名稱就用表中的名稱**（可加後綴區分多個情境）。
- 測試一律跑真的 PostgreSQL（Testcontainers），不用假的 repository。
- 標「併發」的規則要用同時送出的請求測（→ A-12）。
- 標「決定」的是規劃時替開發者選的預設，清單在 [decisions.md](decisions.md)；改了要同步改這裡。
- 「實際開放中」指：狀態是開放中，而且沒有截止時間或截止時間還沒到（→ A-1）。
- 「經營者」指某個團購或活動的創建者與管理員；系統管理員在每一個上都等同創建者。
- 「成員」指在某個團購下單、或在某個活動報名的使用者。

## 身分、角色與登入

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| AU-01 | 第一次以某個登入方式登入時建立新使用者與一筆身分對應；之後同一組（登入方式、外部識別碼）登入回到同一位使用者 | `TestRule_AU01_LoginCreatesUserOnceThenReuses` |
| AU-02 | 不依 Email 合併使用者：兩種登入方式即使 Email 相同也是兩位使用者 | `TestRule_AU02_SameEmailDifferentProviderIsDifferentUser` |
| AU-03 | 從個人頁開始的登入流程是「綁定」：把新的身分掛到目前的使用者；該身分已屬於別人、或自己已綁過同一種登入方式的另一個外部帳號時拒絕（回錯誤代碼，不是伺服器錯誤）。是綁定還是登入在流程開始時就決定，不在回呼時才看有沒有 session（→ A-13） | `TestRule_AU03_LinkIdentityToCurrentUser` |
| AU-04 | 解除綁定時至少要保留一個登入方式 | `TestRule_AU04_CannotUnlinkLastIdentity` |
| AU-05 | 登入狀態是資料庫裡的 session；Cookie 只放隨機字串，資料庫只存它的雜湊；session 滑動到期，但從建立起最長 90 天（→ A-13） | `TestRule_AU05_SessionTokenStoredHashedOnly` |
| AU-06 | 登出刪除 session，舊 Cookie 立即失效 | `TestRule_AU06_LogoutInvalidatesSession` |
| AU-07 | 每次請求都查當下的角色與停權狀態；角色變更立即生效 | `TestRule_AU07_RoleChangeTakesEffectImmediately` |
| AU-08 | 停權的人帶著 session 或存取權杖的請求一律被拒絕（公開的 RPC 也是），他的 session 全部刪除；訂單與報名保留 | `TestRule_AU08_SuspendedUserIsRejectedEverywhere` |
| AU-09 | 全域角色三種：使用者、主辦人、系統管理員；只有系統管理員能改角色與停權；不能把自己降級或停權（避免沒有系統管理員）（主辦人是刻意的設計） | `TestRule_AU09_OnlySysadminChangesRolesAndSuspension` |
| AU-10 | 第一位系統管理員由部署的人在主機上執行指令指定（`cmd/admin promote <使用者 ID>`）；使用者 ID 顯示在個人頁。沒有任何 HTTP 途徑能做這件事 | `TestRule_AU10_PromoteCommandMakesSysadmin` |
| AU-11 | 開發用假登入只在 `APP_ENV=development` 而且 `BUYGO_DEV_LOGIN=true` 時存在；`APP_ENV` 是其他值或沒設而又開啟時，程式拒絕啟動 | `TestRule_AU11_DevLoginOnlyInDevelopment` |
| AU-12 | 登入回呼要驗證 state；不符就拒絕（→ A-13） | `TestRule_AU12_CallbackRejectsBadState` |
| AU-13 | 顯示名稱與頭像第一次登入時帶入（名稱的整理見 A-13：取前 50 個字、空的用帳號名稱或「使用者」）；之後登入一律不更新顯示名稱、頭像與 Email（資料表沒有「改過沒」的旗標，所以不論使用者有沒有改過都不覆蓋） | `TestRule_AU13_LoginDoesNotOverwriteDisplayName` |
| AU-15 | 使用者可以刪除自己（開發者 2026-12-14 決定，→ A-13c）：使用者紀錄留著、標上刪除時間，名稱改成「已刪除的使用者」，頭像、Email、預設聯絡方式清空，角色變回使用者；登入方式、session、存取權杖、常用管理員（自己的名單與別人名單上的自己）、管理員身分都刪除，自己做的、還沒用也還沒撤銷的邀請連結撤銷（GB-24）；自己每一張訂單與報名的聯絡方式、收件資料、門市、超商連結、備註、付款紀錄的後五碼與付款被退回時寫給他的理由都清掉（退回的付款本身與金額留著），自己開的團購與活動的主辦人聯絡方式與轉帳說明也清掉。商品、金額、付款紀錄與出席不變；經營者寫的加減項說明（AJ-05）跟著金額留著，因為它解釋一筆留在經營者帳上的金額 | `TestRule_AU15_DeleteMeClearsPersonalData` |
| AU-16 | 有這些時不能刪除自己，並列出是哪幾筆：沒封存的團購裡，有商品還沒發送完成（標記失敗的不算）或還沒付清的訂單；還沒結束、也沒封存的活動的報名；自己開的、還沒封存的團購或活動（草稿也算）。溢付不擋 | `TestRule_AU16_DeletionBlockedByOpenBusiness` |
| AU-17 | 系統管理員不能刪除自己（要先由別的系統管理員改掉角色）；停權的人不能（AU-08）；存取權杖不能；要帶自己目前的名稱才會刪除 | `TestRule_AU17_WhoCanDeleteThemselves` |
| AU-18 | 刪除後沒有反悔期：用同一個登入方式登入是全新的使用者；系統管理員的使用者清單、用 ID 查人、代建訂單與報名、轉移、`cmd/admin` 都當作沒有這個人；他留下的團購或活動轉移給別人時，他不會變成管理員（GB-11 的例外）；經營者仍看得到他留下的訂單與報名 | `TestRule_AU18_DeletedUserIsGone`、`TestRule_AU18_TransferFromDeletedCreator` |
| AU-19 | 刪除與下單、報名、付款、綁定登入方式同時發生時，不會留下刪除後才寫進去的個資（併發） | `TestRule_AU19_DeletionVersusConcurrentWrites`、`TestRule_AU19_OrderForSomeoneBeingDeleted`、`TestRule_AU19_OrderAppearsDuringDeletion`、`TestRule_AU19_CreatingWithAManagerBeingDeleted`（開團購時列在請求裡的管理員也一樣：已刪除或剛好被刪就是 `NotFound`，不會留下已刪除的管理員） |
| AU-20 | 還原備份後，備份之後才刪除自己的人會回來；部署的人可以在主機上執行 `cmd/admin delete-user <使用者 ID>...`（沒有 ID 或只給 `-` 時，從標準輸入一行讀一個 ID，空行略過）再刪一次。只有主機上的營運者做得到：沒有 RPC，網路上沒有任何途徑。做的事和 AU-15 完全一樣，也守同樣的規則：AU-16 的任何一項、系統管理員（AU-17）、停權的人都不刪，列出擋住的團購或活動的 ID，沒有強制刪除的辦法；只有「本人這次請求」才有的條件（登入狀態、存取權杖、輸入名稱）不看。每個 ID 各自一筆交易，一個失敗不影響其他；已經刪除的回報「已刪除」，不算失敗，所以重跑是安全的；全部是「刪除」或「已刪除」才以 0 結束。輸出只有 ID，沒有名稱或 Email | `TestRule_AU20_OperatorRedoesDeletion`、`TestRule_AU20_UsageListsBothCommands` |
| TK-01 | 存取權杖明文只在產生時回傳一次；資料庫只存雜湊 | `TestRule_TK01_TokenPlaintextReturnedOnce` |
| TK-02 | 權杖的權限等同產生它的人，包含他當下的角色與停權狀態 | `TestRule_TK02_TokenActsAsOwnerWithCurrentRole` |
| TK-03 | 過期或已撤銷的權杖被拒絕 | `TestRule_TK03_ExpiredOrRevokedTokenRejected` |
| TK-04 | 能產生權杖的人：主辦人、系統管理員、任何一個團購或活動的創建者或管理員 | `TestRule_TK04_OnlyManagersCanCreateTokens` |
| TK-05 | 用存取權杖驗證的請求不能：產生權杖、解除綁定登入方式、接受管理員邀請、刪除自己、轉移團購或活動（`TransferGroupBuy`、`TransferEvent`）、從常用管理員直接加管理員（`AddManagersFromFavorites`、`AddEventManagersFromFavorites`）、產生管理員邀請連結（`CreateManagerInvite`、`CreateEventManagerInvite`，連結誰都能接受，等於加管理員）、呼叫任何「限系統管理員」的 RPC（回 `PermissionDenied`，在查任何資料之前）。其他 RPC 不變，包含 `RemoveManager`、`RevokeManagerInvite` | `TestRule_TK05_TokenCannotMintTokensOrAdminister`、`TestRule_TK05_TokenCannotAcceptManagerInvite`、`TestRule_TK05_TokenCannotTransferOrAddManagers` |
| AZ-01 | 請求裡的每一個 ID 都要連同它所屬的團購或活動一起查出來，權限對**那一個**團購或活動檢查；不存在、型別不對（例如把報名的付款紀錄拿去呼叫團購的 RPC）、下層 ID 不屬於請求裡的上層，或屬於呼叫者看不到的團購或活動（例如別人的草稿），回 `NotFound`；屬於他看得到（例如已開放）但不歸他管的團購或活動，回 `PermissionDenied`；邀請與付款紀錄這類只有經營者或本人看得到的資料，別人的 ID 一律 `NotFound`（開發者 2026-12-08 決定；→ A-13「請求裡的 ID」） | `TestRule_AZ01_ForeignIdsRejected` |
| UR-01 | 所有網址欄位（來源連結、外部圖片、超商系統連結）只收 `https://`，最長 2,000 字，要有主機名稱；不合就拒絕 | `TestRule_UR01_UrlFieldsValidated` |
| PG-01 | 每個列表型 RPC 都收 `Page`、回 `PageInfo`（總筆數不受分頁影響）：沒帶筆數時 50 筆，最多 200 筆，負數拒絕；排序固定、最後依 ID，逐頁讀完不重複也不漏。`GetMyTodos` 與 `GetMyDeletionBlockers` 例外，一次回本人全部要處理的事 | `TestRule_PG01_ListsArePaged` |
| AU-14 | 以 Cookie 驗證的請求（所有 ConnectRPC 呼叫與 `POST /auth/*`），Origin 標頭存在時必須等於設定的本站來源（→ A-13） | `TestRule_AU14_CrossOriginWriteRejected` |

## 團購的生命週期與權限

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| GB-01 | 只有主辦人與系統管理員能開新團購（刻意的設計） | `TestRule_GB01_OnlyOrganizerCreatesGroupBuy` |
| GB-02 | 狀態：草稿、開放中、已截止、已封存。允許的轉換見 → A-1 | `TestRule_GB02_StatusTransitions` |
| GB-03 | 到截止時間視同已截止，不靠排程改狀態 | `TestRule_GB03_DeadlinePassedCountsAsClosed` |
| GB-04 | 已截止可改回開放中；此時若截止時間已過，必須同時給新的截止時間或清空它 | `TestRule_GB04_ReopenRequiresFutureOrEmptyDeadline` |
| GB-05 | 草稿只有經營者與系統管理員讀得到，直接用 ID 讀也擋 | `TestRule_GB05_DraftHiddenFromOthers` |
| GB-06 | 訪客可讀開放中與已截止、而且設成「所有人」看得到的團購（設成「登入的人」的見 GB-25）；已封存只有經營者、系統管理員，以及在這個團購有訂單（活動：有報名）的人看得到 | `TestRule_GB06_GuestSeesOpenAndClosedOnly`、`TestRule_GB06_ArchivedReadableByMembers` |
| GB-07 | 管理員以邀請連結加入：連結有期限、可撤銷、只存雜湊、**只能用一次**；任何登入的使用者都能接受 | `TestRule_GB07_InviteLinkMakesManager` |
| GB-08 | 過期、已撤銷或已用過的邀請不能用；已是創建者或管理員的人開啟時不重複加入，也不消耗這個邀請 | `TestRule_GB08_ExpiredRevokedOrUsedInviteRejected` |
| GB-09 | 管理員能做創建者能做的事，除了：增減管理員、封存、刪除、轉移（例外：管理員可以把自己移除，FM-04） | `TestRule_GB09_ManagerCannotManageManagersArchiveDeleteTransfer` |
| GB-10 | 刪除只限沒有任何訂單的團購；有訂單時只能封存 | `TestRule_GB10_DeleteOnlyWithoutOrders` |
| GB-11 | 轉移創建者身分：新創建者必須是已存在的使用者；原創建者變成管理員 | `TestRule_GB11_TransferMakesOldCreatorManager` |
| GB-12 | 系統管理員對每個團購等同創建者 | `TestRule_GB12_SysadminActsAsCreator` |
| GB-13 | 被取消主辦人身分的人仍可經營既有的團購，但不能開新的 | `TestRule_GB13_DemotedOrganizerKeepsExisting` |
| GB-14 | 改收款時機時記下時間；其他設定的修改不動這個時間 | `TestRule_GB14_PaymentTimingChangeRecorded` |
| GB-15 | 取貨方式每種最多一筆；至少要開一種才能改成開放中 | `TestRule_GB15_OpenRequiresAtLeastOnePickupOption` |
| GB-16 | 付款方式（現金、轉帳）至少要開一種才能改成開放中 | `TestRule_GB16_OpenRequiresAtLeastOnePaymentMethod` |
| GB-17 | 團購已有任何訂單明細後，計價方式與來源幣別不能改（決定） | `TestRule_GB17_PricingModeAndCurrencyLockedOnceOrdered` |
| GB-19 | 訪客與一般成員讀團購時拿不到主辦人私下的設定：實際結匯匯率只給經營者；轉帳說明與超商系統的共用連結只給經營者與在這個團購有訂單的人；列表一律不帶這三項（付款方式開了哪幾種仍然公開）（付款方式是團購的設定） | `TestRule_GB19_PublicViewHidesPrivateSettings` |
| GB-18 | 改設定時，新的截止時間若會讓已截止的團購變回開放中，拒絕；重新開放只能用改狀態的動作 | `TestRule_GB18_DeadlineEditCannotSilentlyReopen` |
| GB-20 | 改設定時拿掉了某種取貨方式，而有任何訂單選了這種取貨方式 → 整個修改拒絕（`FailedPrecondition`，訊息寫出有幾張訂單用它，例如「有 3 張訂單選了宅配，不能拿掉」）；不論團購是什麼狀態（開發者 2026-11-16 決定，→ A-1） | `TestRule_GB20_CannotRemovePickupOptionInUse` |
| GB-21 | 團購狀態不是草稿時（開放中、已截止、已封存），改設定後取貨方式至少要留一種、付款方式（現金、轉帳）至少要留一種，否則整個修改拒絕（`FailedPrecondition`）；草稿可以暫時都不開（開發者 2026-11-16 決定，→ A-1） | `TestRule_GB21_NonDraftKeepsPickupAndPaymentMethod` |
| GB-22 | 團購封存滿 90 天後，清掉它所有訂單的收件人、電話、地址，以及付款紀錄的帳號後五碼；取貨方式、超商與門市、聯絡方式、備註、訂單內容、金額與其他欄位都不變。還原成已截止就不算，再封存時從那一刻重新計算（開發者 2026-12-13 決定，→ A-13b） | `TestRule_GB22_ArchivedPersonalDataClearedAfter90Days` |
| GB-23 | 團購設定有「主辦人聯絡方式」：選填，最多 5 個，每個都要有稱呼（50 字內）、平台、帳號（100 字內）；創建者與管理員都能改。可見度一個設定管全部：「已下單的人」（預設）或「所有人」（讀得到這個團購的每一個人；團購設成「所有人」看得到時含訪客，GB-25）。經營者與系統管理員一定拿得到；其他人看不到時整個設定都是空的；列表一律不帶（開發者 2026-12-13 決定，→ A-1b） | `TestRule_GB23_OrganizerContacts` |
| GB-24 | 一個人不再是某個團購或活動的創建者或管理員時（創建者把他移除、他自己退出、他刪除自己），他為那個團購或活動做的、還沒用也還沒撤銷的邀請連結，在同一筆交易裡撤銷：之後預覽回 `NotFound`，接受回 `INVITE_UNUSABLE`（與任何已撤銷的邀請相同），設定頁的邀請清單不列出。只影響他自己的邀請、而且只影響他不再經營的那一個（刪除自己則是所有的）；還在經營的人所做的邀請與已被用過的邀請不動。轉移（GB-11）原創建者留下當管理員，所以不撤銷；停權（AU-08）不算，停權者的邀請照常有效。活動比照（EV-01）。系統管理員的角色被改成別的（降級）時，他以系統管理員身分（GB-09）為別人的團購或活動做的、還沒用也還沒撤銷的邀請同樣在同一筆交易裡撤銷；他自己創建或管理的那個團購或活動的邀請不動，已被用過的邀請不動；升級、以及不涉及系統管理員的角色互換（例如主辦人與使用者）不撤銷任何邀請；被 AU-09 拒絕的角色變更什麼都不改。降級的交易提交之後，用已過期的角色送來的建立邀請也被拒絕（`PermissionDenied`），不會留下沒被撤銷的新邀請 | `TestRule_GB24_RemovedManagersUnusedInvitesAreRevoked`、`TestRule_GB24_RemovedEventManagersUnusedInvitesAreRevoked`、`TestRule_GB24_DeleteMeRevokesEveryUnusedInvite`、`TestRule_AU19_DeletionVersusConcurrentWrites`、`TestRule_GB24_DemotedSysadminsUnusedInvitesAreRevoked`、`TestRule_GB24_DemotedSysadminMakesNoNewInvite`、`TestRule_GB24_DemotionVersusAcceptingAnInvite` |
| GB-25 | 團購設定有「誰看得到」，二選一：「所有人（會出現在首頁）」（預設；請求沒給也是這個，建立時與既有的團購都是）或「登入的人（要有連結，不在首頁）」（開發者 2026-12-19 決定）；不認得的值 `InvalidArgument`。設成「登入的人」的團購：任何人都不會在首頁看到它（不是主打、不在列表，HM-04），經營者與系統管理員也一樣；任何登入的人（含存取權杖）有連結就讀得到，也能照常下單，不必邀請；沒登入的人讀它得到 `Unauthenticated`，回應裡沒有團購的任何內容（連名稱都沒有）。`GetGroupBuy` 檢查的順序：團購不存在 `NotFound`；GB-05、GB-06 判斷這個呼叫者讀不讀得到，讀不到 `NotFound`；然後才看登入。所以訪客對草稿與已封存的團購仍是 `NotFound`，不會因為這個回答而知道有它；只有訪客在開放中與已截止（含過了截止時間）的才得到 `Unauthenticated`。其他呼叫者的答案和設成「所有人」時完全一樣。創建者、管理員與系統管理員在草稿、開放中、已截止時都能改這個設定，權限照 AZ-01 不變（已封存的團購要先還原才能改任何設定，GB-18）。已經下單的人不受影響：我的訂單、訂單頁、「我要處理的事」照常。圖片的網址不在這個設定的範圍內：它含一段隨機的 ID，沒登入也打得開（已知，接受） | `TestRule_GB25_ReadingASignedInGroupBuy`、`TestRule_GB25_SettingIsSavedByCreateAndUpdate`、`TestRule_GB25_StrangerCannotChangeWhoSees`、`TestRule_GB25_GroupBuyListsAndFeaturedLeaveOutSignedIn`、`TestRule_GB25_ParseTakesEveryoneForUnspecified`、`TestRule_GB25_ParseRefusesAnUnknownValue`、`TestRule_GB25_OnlyEveryoneIsListedAndReadableByGuests`、`TestRule_GB25_VisibilityProtoMapping`、`TestRule_GB25_GroupBuyHandlerCarriesTheSetting`、`TestMigrations_ItemVisibility` |

## 常用管理員

創建者可以記下常合作的管理員，開新的團購或活動時直接勾選加入，不必再發邀請連結（開發者 2026-11-16 確認）。

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| FM-01 | 每位使用者有一份常用管理員名單，團購與活動共用。加入名單的人在加入當下必須是「我創建的某個團購或活動」的管理員（代表他接受過我的邀請；「我創建的」只看創建者欄位，系統管理員不因為 GB-12 而算成每個團購的創建者）；不能加自己；最多 50 人；重複加入不出錯 | `TestRule_FM01_FavoriteMustBeManagerOfMine` |
| FM-02 | 創建者可以把**自己名單裡**的人直接加為某個團購或活動的管理員，不需要對方接受。請求裡有不在呼叫者名單上的人就整個拒絕（`NotFound`）；已經是創建者或管理員的人略過不出錯 | `TestRule_FM02_AddManagersFromFavorites` |
| FM-03 | 名單與實際的管理員身分互不影響：從名單移除某人，他仍是已加入的團購與活動的管理員；某人被移出管理員或自己退出，仍留在名單上 | `TestRule_FM03_FavoritesIndependentOfMembership` |
| FM-04 | 管理員可以把自己從團購或活動的管理員移除（`RemoveManager`、`RemoveEventManager` 的對象是自己）；退出後仍留在創建者的常用管理員名單上（開發者 2026-11-16 確認）；移除別人仍只有創建者（與系統管理員）能做；對象不是管理員時回 `NotFound` | `TestRule_FM04_ManagerCanLeave` |
## 商品、規格與價格

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| PR-01 | 沒有變體的商品恰好有一個規格，名稱是空字串，這就是「預設規格」（`is_default = true`）；數量上限與每人限購一律掛在規格上，沒有變體的商品就掛在預設規格上。請求的 `specs` 是空的 → 建立一個沒有上限的預設規格；`specs` 只有一個而且名稱是空字串 → 它就是預設規格（帶著它的上限、限購、圖片）；有兩個以上規格時任何一個名稱是空的 → `InvalidArgument`（→ A-1e） | `TestRule_PR01_ProductWithoutSpecsGetsDefaultSpec` |
| PR-02 | 台幣價格 = 原始價格 × 匯率，依進位方式進位到 10 的 N 次方；全程十進位，不經浮點數（→ A-2） | `TestRule_PR02_PriceConversionIsExactDecimal` |
| PR-03 | 商品可覆寫團購的匯率與進位；沒覆寫就沿用團購的 | `TestRule_PR03_ProductOverridesRateAndRounding` |
| PR-04 | 改團購的報價匯率或進位後，沒覆寫的商品價格跟著重算；既有訂單明細的單價不變 | `TestRule_PR04_RateChangeRecomputesProductsNotOrders` |
| PR-05 | 已有訂單明細參照的商品與規格不能刪除 | `TestRule_PR05_CannotDeleteReferencedProductOrSpec` |
| PR-06 | 更新商品以規格 ID 比對：有 ID 的更新、沒 ID 的新增、沒出現的刪除（受 PR-05 限制）；ID 不是這項商品的規格時拒絕。預設規格不可以被「刪掉再建一個」：`specs` 是空的時，商品現在只有預設規格就整個不動（ID、上限都保留），現在有具名的規格就 `InvalidArgument`；名稱為空的那一個規格一律對應到現有的預設規格（→ A-1e） | `TestRule_PR06_UpdateProductMatchesSpecsById` |
| PR-07 | 數量上限不能改到比該規格目前非失敗的已訂數量還少；與同時進來的下單不會互相穿透（改之前先鎖規格列） | `TestRule_PR07_MaxQuantityNotBelowOrdered` |
| PR-08 | 批次建立商品：全部成功才寫入；試跑模式只回報每一項的錯誤、不寫入 | `TestRule_PR08_BatchAddIsAllOrNothingWithDryRun` |
| PR-09 | 套用匯率進位模板或規格模板是複製：之後改模板不影響已套用的團購與商品 | `TestRule_PR09_ApplyingTemplateCopiesValues` |
| PR-10 | 模板的新增、修改、刪除限系統管理員；主辦人、系統管理員與任何團購或活動的經營者可讀 | `TestRule_PR10_TemplatesWritableBySysadminOnly` |
| PR-11 | 整單結算的團購不允許商品覆寫匯率與進位（決定） | `TestRule_PR11_WholeOrderModeRejectsProductOverrides` |
| PR-12 | 把團購改成整單結算時，只要有任何一項商品覆寫了匯率或進位，整個修改拒絕（`FailedPrecondition`，訊息列出那些商品的名稱）；不自動清掉覆寫，由主辦人先到商品頁清掉（開發者 2026-11-16 決定，→ A-1） | `TestRule_PR12_SwitchToWholeOrderRejectedWhileOverridesExist` |
| PR-13 | 具名的規格可以自訂原始價格（空 = 沿用商品的，即所有規格同價）；預設規格不可自訂（`InvalidArgument`）。每個規格的台幣價格 `price_final` = 自己的原始價格（沒有就用商品的）以商品的有效匯率與進位照 A-2 換算；建立、更新商品與 PR-04 重算時一起算；整單結算的團購也可以自訂；下單的單價取規格的 `price_final`，整單結算取規格的有效原始價格（開發者 2026-12-08 決定，→ A-2） | `TestRule_PR13_SpecOverridesPrice` |
| UP-01 | 只有主辦人、系統管理員、或任何團購與活動的經營者能上傳圖片；限圖片類型與大小，每人在任何 24 小時內最多 100 張（被拒絕的不算，但解開後才發現損壞的算一張；計數放在 API 的記憶體裡，見 A-16b）；伺服器轉成 WebP 並去掉拍攝地點等中繼資料才存；把物件鍵掛到商品或團購上時，後端要確認那個物件存在、而且是呼叫者自己上傳的（→ A-16b） | `TestRule_UP01_UploadRestricted` |
| UP-02 | 上傳圖片時，標頭就能判斷的拒絕，在讀本文之前送出，不讀本文、不排隊等位子、也不把本文讀完：依序是沒登入、不能上傳、今天的次數已用完（只問不取，真正占一次仍在收下圖片時原子地做，同時送出的請求不會超過上限）、Content-Length 超過請求上限（14 MiB，回 `ResourceExhausted`「圖片超過 10 MiB，請換一張」）。前面的答案先出：沒登入的人聽不到任何關於目標或大小的事，不能上傳的人聽不到次數。沒有 Content-Length 的本文照常讀到上限就停，回同一句；格式、損壞、超過 10 MiB 的圖片仍要讀完才能判斷（開發者 2026-12-18 決定，→ A-16b） | `TestRule_UP02_RefusedFromHeadersWithoutReadingTheBody`、`TestRule_UP02_AdmitAnswersWithoutReadingTheBody`、`TestRule_UP02_DailyCountAskedBeforeTheBody`、`TestRule_UP02_PermissionIsAnsweredBeforeTheCount` |
| UP-03 | 同時最多 8 個上傳，第 9 個起排隊，最多等 20 秒，等的時候不讀本文、不占每日次數；等不到就回 `ResourceExhausted`（HTTP 429）、`Retry-After: 5` 與「上傳圖片的人太多，請稍後再試」。20 秒比伺服器的讀取與寫入逾時（各 30 秒）至少短 5 秒，所以回答送得出去，不會變成空回應或 502（開發者 2026-12-18 決定，→ A-16b） | `TestRule_UP03_WaitingUploadIsAnsweredInTime` |

## 下單

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| OR-01 | 一人對一個團購只有一張訂單；同時送兩次也只會有一張（併發） | `TestRule_OR01_OneOrderPerUserPerGroupBuy` |
| OR-02 | 使用者只能在團購實際開放中時儲存訂單 | `TestRule_OR02_SaveRejectedWhenNotOpen` |
| OR-03 | 儲存時送每個規格想要的總數量；後端換算成新增或刪減明細（→ A-3） | `TestRule_OR03_SaveConvertsDesiredTotalsToItemChanges` |
| OR-04 | 加訂另起一筆明細、記當下的下單時間；原有明細的下單時間不變 | `TestRule_OR04_AddingMoreCreatesNewItemWithNewTime` |
| OR-05 | 減量從最晚加訂的未下單明細扣起 | `TestRule_OR05_ReducingTakesFromLatestUnorderedFirst` |
| OR-06 | 想要的總數量不能少於該規格已經下單完成之後（且未失敗）的數量 | `TestRule_OR06_CannotGoBelowLockedQuantity` |
| OR-07 | 數量上限是硬上限：規格所有人非失敗明細的數量合計不能超過（併發，→ A-4） | `TestRule_OR07_MaxQuantityIsHardCapUnderConcurrency` |
| OR-08 | 每人限購數量：一位使用者在一個規格的非失敗數量合計不能超過 | `TestRule_OR08_PerPersonLimitEnforced` |
| OR-09 | 逐項定價時，明細在加入當下定住單價；之後改價不影響它 | `TestRule_OR09_UnitPricePinnedAtAdd` |
| OR-10 | 團購有注意事項時，成員自己儲存訂單而訂單上還沒有同意時間，就要帶同意，並記下時間（管理員代建的訂單，成員第一次自己儲存時也要）；同意過之後改注意事項不必重新同意 | `TestRule_OR10_NoticeAgreementRequiredOnce` |
| OR-11 | 下單必填聯絡方式（平台與帳號）；備註選填 | `TestRule_OR11_ContactRequired` |
| OR-12 | 取消訂單的條件：所有非失敗明細都是未下單、團購實際開放中、沒有任何已確認的付款紀錄、沒有任何已確定的分攤金額（→ A-3c）；成功後訂單與其明細、付款紀錄、加減項一併移除 | `TestRule_OR12_CancelConditionsAndRemoval` |
| OR-13 | 儲存時有列出規格、而儲存後訂單完全沒有任何明細時，視同取消訂單，套用 OR-12 的條件；條件不符就整筆拒絕。只改聯絡方式或備註不會觸發 | `TestRule_OR13_SavingEmptyOrderCancelsIt` |
| OR-14 | 訂單內容、聯絡方式、收件資料、付款紀錄只有本人、該團購的經營者、系統管理員讀得到（本人以外的使用者讀不到在使用者端的訂單測試測，經營者讀得到在管理端的 `GetOrder` 測試測） | `TestRule_OR14_OrderPrivateToOwnerAndManagers` |
| OR-15 | 使用者端的請求不能設定或改變商品狀態 | `TestRule_OR15_UserCannotSetItemStatus` |
| OR-16 | 成員改訂單與管理員推進狀態同時發生時，已經下單完成的明細不會被刪掉或減量（併發） | `TestRule_OR16_SaveCannotRemoveItemsAdvancedConcurrently` |
| OR-18 | 文字欄位有長度上限：備註 500、地址 200、收件人與電話與門市各 50、聯絡帳號 100；超過就拒絕。長度一律以字元（Unicode 碼位）計，和資料表的 `length()` 相同：Go 用 `utf8.RuneCountInString`，不可以用 `len()`（那是位元組，一個中文字算 3）；其他表的文字上限（名稱、說明、標題）照同一個算法。單一請求最大 1 MiB（這個是位元組） | `TestRule_OR18_TextLengthLimits` |
| OR-17 | 同一個請求裡同一個規格出現兩次時拒絕 | `TestRule_OR17_DuplicateSpecInRequestRejected` |
| OR-19 | 訂單帶著團購目前的狀態（依截止時間算出來的，含已封存）與截止時間；我的訂單列表每一張都有，和首頁的團購清單無關。讀取列表的資料庫查詢次數不隨訂單張數增加 | `TestRule_OR19_OrderCarriesGroupBuyStatus`、`TestRule_OR19_ListStatementsDoNotGrowWithOrders`、`TestRule_OR19_ListedGroupBuysEqualGetGroupBuy` |
| OR-20 | 一張訂單的一個規格最多 100,000 個：成員自己存、管理員代為調整都一樣，比較的是請求裡該規格想要的總數量；超過回 `InvalidArgument`，訂單不變 | `TestRule_OR20_LineQuantityBounded` |
| OR-21 | 一張訂單的商品金額（A-5 的商品金額，兩種計價都一樣）絕對值最多 `money.MaxAmount`（1,000,000,000 元）：增加明細的儲存（成員自己存、管理員代為調整）若會讓存完之後的商品金額超過，回 `InvalidArgument`，訂單不變；剛好 1,000,000,000 可以。只減少的儲存不檢查，所以已經超過的訂單還能縮小（→ A-2、A-3） | `TestRule_OR21_OrderGoodsBounded` |

## 取貨

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| PK-01 | 只能選該團購有開放的取貨方式；選定當下把運費記在訂單上 | `TestRule_PK01_PickupMustBeOfferedAndFeeSnapshotted` |
| PK-02 | 必填欄位依取貨方式：自取無；宅配要地址、收件人、電話；店到店（在系統裡填）要超商、門市、收件人、電話；店到店（外部連結）沒有必填欄位，見 PK-05 | `TestRule_PK02_RequiredFieldsPerPickupType` |
| PK-03 | 選取貨方式的時機是「下單時」的團購：第一次儲存訂單必須同時選好取貨方式 | `TestRule_PK03_PickupRequiredAtOrderWhenTimingAtOrder` |
| PK-04 | 時機是「貨到國內後」的團購：下單時（`SaveMyOrder`）不收取貨方式；成員**可以在貨到之前**就用 `UpdateMyPickup` 先選（開發者 2026-11-16 決定），到貨只決定什麼時候提示他選；運費在選定前為 0，選定後才算進應付金額 | `TestRule_PK04_PickupDeferredUntilArrival` |
| PK-05 | 店到店設為外部連結時，超商、門市、收件人、電話四個欄位都不收、沒有一個必填；請求帶了也不報錯，一律清空不存（成員到超商系統填，開發者 2026-11-16 決定）；成員回報「已填好」前必須已有連結（個別連結優先於全團共用） | `TestRule_PK05_ExternalLinkModeFlow` |
| PK-06 | 使用者在自己的訂單還沒有任何明細發送完成前可以改取貨方式，團購封存後不能改；管理員隨時可改（決定） | `TestRule_PK06_PickupChangeWindow` |
| PK-07 | 改取貨方式時運費重新依當下的設定記下（改訂單不會讓運費消失） | `TestRule_PK07_ShippingFeeSurvivesOrderEdits` |
| PK-08 | 每種取貨方式可以有主辦人寫的一句備註（選填、純文字、最長 30 字，例如「面交（限雙北）」）；和運費一樣公開，成員選取貨方式的每個地方與自己的訂單上都看得到；訂單顯示的是**目前**的備註（不像運費那樣在選定時記下），主辦人改了備註，已選的訂單跟著顯示新的（開發者 2026-11-16 決定，→ A-3b） | `TestRule_PK08_PickupOptionNote` |

## 應付金額與付款

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| PY-01 | 應付金額 = 未失敗明細金額 + 運費 + 已確定分攤的費用 + 加減項合計；讀取時計算、不落地（→ A-5） | `TestRule_PY01_PayableFormula` |
| PY-02 | 整單結算：未失敗明細的外幣小計 × 報價匯率後才進位一次 | `TestRule_PY02_WholeOrderRoundsOnce` |
| PY-03 | 一張訂單可有多筆付款紀錄；使用者新增的是待確認 | `TestRule_PY03_MultiplePaymentRecords` |
| PY-04 | 使用者只能改、刪自己待確認的付款紀錄 | `TestRule_PY04_UserEditsOnlyOwnPendingPayments` |
| PY-05 | 付款方式必須是該團購有開放的；轉帳要填後五碼（五個數字）；現金帶了後五碼就清空不存；金額必須大於 0；付款時間必填、不可以晚於現在；一張訂單或一筆報名同時最多 10 筆待確認的付款紀錄 | `TestRule_PY05_PaymentValidation` |
| PY-06 | 付款狀態由已確認的付款合計與應付金額算出：尚未付款、部分付款、已付清、溢付（→ A-6） | `TestRule_PY06_DerivedPaymentStatus` |
| PY-07 | 管理員逐筆確認或退回（退回可附原因）；確認過的可以改成退回，退回的可以改成確認（決定）；確認時要帶看到的金額，與現況不符就拒絕（→ A-6b）（狀態只有這幾種） | `TestRule_PY07_ManagerConfirmsAndRejectsPerRecord` |
| PY-08 | 管理員可代記一筆付款，直接為已確認 | `TestRule_PY08_ManagerRecordedPaymentIsConfirmed` |
| PY-09 | 管理員代記的付款可以是負數，用來記退款，讓溢付能歸零（開發者已確認） | `TestRule_PY09_NegativeManagerPaymentRecordsRefund` |
| PY-10 | 已付清後應付金額改變時，付款紀錄不動，付款狀態與差額照新的金額重算 | `TestRule_PY10_PayableChangeRecomputesStatusAndDifference` |
| PY-12 | 取消訂單與確認付款同時發生時不會兩者都成功（併發） | `TestRule_PY12_CancelAndConfirmPaymentAreExclusive` |
| PY-13 | 應付金額不會是負數：算出來小於 0 時以 0 計 | `TestRule_PY13_PayableNeverNegative` |
| PY-11 | 收款時機只影響提示：不影響應付金額、付款狀態，也不擋任何操作 | `TestRule_PY11_PaymentTimingDoesNotAffectAmounts` |

## 管理端履約

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| IT-01 | 商品狀態七個，掛在訂單明細上；順序只往前，可以跳過中間步驟 | `TestRule_IT01_StatusOnlyMovesForwardMaySkip` |
| IT-02 | 整批推進：一次送多個規格各自的數量，從同一個狀態到同一個狀態；全部成功或全部不變（→ A-7） | `TestRule_IT02_AdvanceIsAllOrNothing` |
| IT-03 | 推進依明細的下單時間先後分配；時間相同時依明細 ID | `TestRule_IT03_AdvanceAllocatesByOrderedAt` |
| IT-04 | 數量不夠分完一筆明細時把它拆開：推進的部分成為新明細，沿用原本的下單時間與單價 | `TestRule_IT04_PartialAdvanceSplitsItem` |
| IT-05 | 要求推進的數量超過該規格在來源狀態的數量時，整批拒絕 | `TestRule_IT05_AdvanceRejectsOverQuantity` |
| IT-06 | 兩位管理員同時推進同一個規格不會重複分配（併發） | `TestRule_IT06_ConcurrentAdvanceDoesNotDoubleAllocate` |
| IT-07 | 預覽回傳的分配結果與實際推進相同，而且不改資料 | `TestRule_IT07_PreviewMatchesAdvanceAndWritesNothing` |
| IT-08 | 依規格標失敗：指定來源狀態與數量，從最晚下單的開始標（→ A-8） | `TestRule_IT08_FailBySpecTakesLatestFirst` |
| IT-09 | 在某張訂單上把單筆明細（可指定部分數量）標為失敗 | `TestRule_IT09_FailSingleItemOptionallyPartial` |
| IT-10 | 失敗的明細不算錢、不佔數量上限與每人限購；失敗不能復原，要補只能由管理員另外加訂（決定） | `TestRule_IT10_FailedItemsFreeCapacityAndAreTerminal` |
| IT-11 | 最終出貨以人為單位：預設把那張訂單所有國內抵達的明細標為發送完成；也可指定下單完成之後的其他明細（→ A-8b） | `TestRule_IT11_DeliverPerOrder` |
| IT-16 | 海外交付：經營者在出貨頁對某一個人打開「海外交付」後，可以把他下單完成之後、還沒到國內的明細一起標為發送完成（就是 IT-11 的「指定明細」，不另設資料）。只有經營者做得到（`MarkOrderDelivered` 是管理端 RPC；成員沒有任何 RPC 能把明細改成發送完成，OR-15）；它不是取貨方式，成員看不到也選不到；訂單上不記「是海外交付」；應付金額與費用分攤照常（CO-03），要少收由主辦人自己記加減項（AJ-05）（開發者 2026-11-16 決定，→ A-8b） | `TestRule_IT16_OverseasHandoverManagerOnly` |
| IT-12 | 未下單的明細不能直接標為發送完成 | `TestRule_IT12_CannotDeliverUnorderedItems` |
| IT-13 | 發送完成只能經由以人為單位的出貨動作，不能經由整批推進 | `TestRule_IT13_AdvanceCannotTargetDelivered` |
| IT-14 | 各規格在各商品狀態的數量彙總與明細加總一致 | `TestRule_IT14_SpecSummaryMatchesItems` |
| IT-15 | 推進與標記失敗同時作用在同一個規格時不會死結，結果的數量合計正確（併發） | `TestRule_IT15_AdvanceAndFailConcurrentlyNoDeadlock` |
| AJ-01 | 管理員可調整任何人未下單的明細（增、減、刪、加新商品）；截止後仍可 | `TestRule_AJ01_ManagerAdjustsUnorderedItemsEvenAfterClose` |
| AJ-02 | 管理員調整時受數量上限限制，不受每人限購數量限制 | `TestRule_AJ02_ManagerAdjustBoundByCapNotPerPersonLimit` |
| AJ-03 | 管理員可替還沒有訂單、但已存在的使用者建立訂單（用對方給的使用者 ID 找人，→ A-13「找使用者」）；此時不檢查注意事項的同意，也不要求取貨方式 | `TestRule_AJ03_ManagerCreatesOrderForExistingUser` |
| AJ-04 | 下單完成之後的明細不能改數量 | `TestRule_AJ04_OrderedItemsQuantityLocked` |
| AJ-05 | 加減項：說明必填、金額不可為 0、可正可負；算進應付金額；成員讀得到 | `TestRule_AJ05_AdjustmentsAffectPayableAndVisibleToMember` |

## 費用、分攤、重新計價與獲利

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| CO-01 | 費用預設不分攤；不分攤或尚未確定分攤的費用不影響任何人的應付金額 | `TestRule_CO01_UnsharedCostDoesNotAffectPayable` |
| CO-02 | 預估分攤讀取時計算、不落地，而且不改資料 | `TestRule_CO02_PreviewShareWritesNothing` |
| CO-03 | 分攤方式：依商品金額比例、依人頭、依件數；只分給有非失敗明細的訂單（→ A-9）。怎麼收到貨不影響分攤：在海外收貨的人（海外交付，IT-16）照樣分攤，不要加任何排除的條件；主辦人要減免就用加減項（AJ-05）手動扣（開發者 2026-11-16 確認） | `TestRule_CO03_SplitMethods` |
| CO-04 | 確定分攤後各人的分攤金額定住：之後訂單變動、新訂單都不改變它 | `TestRule_CO04_ConfirmedSharesAreFrozen` |
| CO-05 | 已確定分攤的費用不能刪除、不能改金額與分攤方式；要改必須先取消分攤（決定） | `TestRule_CO05_ConfirmedCostLockedUntilUnconfirmed` |
| CO-06 | 費用的幣別只能是新台幣或該團購的來源幣別；換成台幣用實際結匯匯率，沒填就用報價匯率（決定） | `TestRule_CO06_CostCurrencyAndConversion` |
| CO-07 | 重新計價只用於逐項定價：把所有未失敗明細的單價改成商品目前的台幣價格；預覽不改資料（→ A-10） | `TestRule_CO07_RepricePreviewAndApply` |
| CO-08 | 獲利試算：收入不含代收的國內運費；成本用實際結匯匯率，沒填就用報價匯率（→ A-11） | `TestRule_CO08_ProfitSummaryFormula` |
| CO-09 | 獲利試算、費用、分攤只有創建者、管理員、系統管理員讀得到；成員只看得到自己被分到的金額 | `TestRule_CO09_CostsVisibleToManagersOnly` |

## 活動報名

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| EV-01 | 只有主辦人與系統管理員能開新活動；狀態、截止、可見範圍、邀請、封存、刪除、轉移比照團購（GB-02 到 GB-13、GB-19 的轉帳說明；「誰看得到」是 EV-07） | `TestRule_EV01_EventLifecycleMirrorsGroupBuy` |
| EV-02 | 活動建立後所有設定都能改，包含報名截止時間與付款方式；但狀態不是草稿時付款方式至少要留一種（比照 GB-21 的付款那一半，否則 `FailedPrecondition`） | `TestRule_EV02_AllEventSettingsEditable` |
| EV-03 | 項目的上限不能改到比已報名的名額還少；已有人報名的項目不能刪除；更新活動時項目的 ID 不是這個活動的就拒絕 | `TestRule_EV03_ItemCapAndDeleteGuards` |
| EV-04 | 活動封存滿 90 天後，清掉它所有報名的付款紀錄的帳號後五碼；其他都不變；還原與再封存比照 GB-22（→ A-13b） | `TestRule_EV04_ArchivedAccountDigitsClearedAfter90Days` |
| EV-05 | 活動設定的「主辦人聯絡方式」比照 GB-23，「已下單的人」換成「已報名的人」 | `TestRule_EV05_OrganizerContacts` |
| EV-06 | 活動有「時區」（IANA 名稱，例如 `Asia/Tokyo`），開始與結束時間照它顯示與輸入。建立時沒給就用預設時區；更新時沒給、名稱不存在、`Local` 都拒絕（`InvalidArgument`）。預設時區是部署時的設定值 `BUYGO_DEFAULT_TIME_ZONE`，沒設是 `Asia/Taipei`，設錯就不啟動（開發者 2026-12-13 決定） | `TestRule_EV06_EventTimeZone` |
| EV-07 | 活動設定的「誰看得到」比照 GB-25：預設「所有人（會出現在首頁）」，或「登入的人（要有連結，不在首頁）」；`GetEvent` 的檢查順序同樣是不存在、GB-05 與 GB-06（活動：已封存還包含有報名的人）讀不到的 `NotFound`、然後才是訪客的 `Unauthenticated`；列表與主打不含設成「登入的人」的活動（HM-04） | `TestRule_EV07_ReadingASignedInEvent`、`TestRule_EV07_EventListsAndFeaturedLeaveOutSignedIn`、`TestRule_EV07_EventHandlerCarriesTheSetting`，設定的儲存與權限見 `TestRule_GB25_SettingIsSavedByCreateAndUpdate`、`TestRule_GB25_StrangerCannotChangeWhoSees` |
| RG-01 | 一人對一個活動只有一筆報名；同時送兩次也只會有一筆（併發） | `TestRule_RG01_OneRegistrationPerUserPerEvent` |
| RG-02 | 項目沒開「允許多名額」時每人只能報 1 個名額；名額數必須大於 0 | `TestRule_RG02_QuantityRules` |
| RG-03 | 報名上限是硬上限，以名額數計；額滿就擋，不做候補（併發） | `TestRule_RG03_ItemCapIsHardUnderConcurrency` |
| RG-04 | 有人取消或減少名額後，名額立即釋出 | `TestRule_RG04_CancelFreesSeats` |
| RG-05 | 報名下限只標示，不自動取消 | `TestRule_RG05_MinimumIsInformationalOnly` |
| RG-06 | 多項目優惠只看不同項目數；多條規則取折最多的一條；折扣不超過小計；折扣在每次儲存報名時依當下的規則算出並記在報名上，之後改優惠規則不影響已存的報名（開發者已確認，→ A-14） | `TestRule_RG06_DiscountByDistinctItems` |
| RG-07 | 報名項目在加入當下定住價格；之後改項目價格不影響；改名額數不改這個價格 | `TestRule_RG07_ItemPricePinned` |
| RG-08 | 第一次報名要求活動實際開放中；之後修改要求活動實際開放中而且「允許報名者修改」是開的 | `TestRule_RG08_ModifyRequiresOpenAndAllowModification` |
| RG-09 | 管理員隨時可以改任何人的報名，仍受名額上限限制；替人建立報名時不檢查注意事項的同意 | `TestRule_RG09_ManagerAdjustsAnytimeWithinCap` |
| RG-10 | 取消報名的條件：可修改（RG-08）而且沒有任何已確認的付款紀錄；成功後報名移除。管理員移除報名（`RemoveRegistration`）不看 RG-08，但已確認的付款合計必須是 0（有收過錢要先代記一筆負數的退款）（開發者已確認） | `TestRule_RG10_CancelConditions` |
| RG-11 | 應付金額 = 報名項目金額合計 − 多項目優惠；付款紀錄與付款狀態和團購共用同一套（PY-03 到 PY-10） | `TestRule_RG11_PayableAndSharedPaymentRules` |
| RG-12 | 活動有注意事項時，成員自己儲存報名而報名上還沒有同意時間，就要帶同意（同 OR-10） | `TestRule_RG12_NoticeAgreementRequiredOnce` |
| RG-13 | 依項目篩選報名者時，只回有報那個項目的人 | `TestRule_RG13_FilterRegistrationsByItem` |
| RG-14 | 報名必填聯絡方式（平台與帳號）；備註選填；長度上限同 OR-18 | `TestRule_RG14_ContactRequired` |
| RG-15 | 報名帶著活動目前的狀態（依報名截止時間算出來的，含已封存）與報名截止時間；我的訂單的活動區每一張都有，和公開的活動清單無關（比照 OR-19） | `TestRule_RG15_RegistrationCarriesEventStatus` |
| RG-16 | 一張報名的一個項目最多 100,000 個名額：成員自己存、管理員代為調整都一樣；超過回 `InvalidArgument`，報名不變 | `TestRule_RG16_ItemQuantityBounded` |
| RG-17 | 一張報名的金額（各項目單價 × 數量的合計，未扣多項目優惠）最多 `money.MaxAmount`（1,000,000,000 元）：儲存（成員自己存、管理員代為調整）若讓合計超過，回 `InvalidArgument`，報名不變；剛好 1,000,000,000 可以 | `TestRule_RG17_RegistrationTotalBounded` |
| RG-18 | 管理員（系統管理員比照）不能替被停權的人建立報名：`AdjustRegistration` 要新建報名而對方已停權，回 `FailedPrecondition`（「這位使用者已被停權，不能替他建立報名」），什麼都不寫入；停權的人已經有的報名照樣能調整（和 AJ-03 對訂單一樣）；已刪除的人仍是 `NotFound` | `TestRule_RG18_NoNewRegistrationForSuspendedPerson`、`TestRule_RG18_SuspensionWhileRegistrationWaits` |

## 出席與報到

出席紀錄是必做；報到碼（QR）的查詢與畫面是可以跳過的部分（開發者 2026-11-16 確認）。

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| AT-01 | 經營者可以登記每個報名項目的已到名額數，範圍是 0 到那個項目報的名額數；記下最後修改的時間與修改的人（經營者在名單上看得到）；請求要帶「我看到的已到數」，和現在的不同就拒絕並請對方重新整理（兩位幫手同時登記時不會互相蓋掉）；已封存的活動不能改 | `TestRule_AT01_AttendanceWithinQuantity` |
| AT-02 | 名額數不能改到比已到的少；已有已到名額的項目不能從報名裡拿掉；有任何已到名額的報名不能取消或移除（要先把已到改回 0）。成員自己改與管理員代改都適用（`BELOW_ATTENDED`） | `TestRule_AT02_CannotReduceBelowAttended` |
| AT-03 | 成員看得到自己報名的已到名額數，不能改；報名名單可以只列「還沒到齊」的報名，並回傳每個項目的已到與已報合計 | `TestRule_AT03_AttendanceVisibleAndFilterable` |
| QR-01 | 每筆報名建立時產生一個隨機的報到碼（用 `NewSecret()` 的明文），唯一、之後不變；只有「限報名者本人呼叫」的 RPC（`SaveMyRegistration`、`GetMyEventRegistration`、`GetMyRegistrations` 與三個 `…MyRegistrationPayment`）把它回給本人；管理端的 RPC 一律回空字串，即使呼叫者就是報名者本人（例如經營者在名單裡看到自己的報名） | `TestRule_QR01_CheckinCodeOnlyToOwner` |
| QR-02 | 用報到碼查報名：只有那個活動的經營者查得到；查無此碼與不是經營者回一模一樣的 `NotFound` | `TestRule_QR02_LookupByCodeManagersOnly` |
## 首頁、公告與系統管理

| 編號 | 規則 | 測試名稱 |
|---|---|---|
| HM-01 | 主打的是最快截止、實際開放中的團購；沒有時是最快截止的報名中活動；都沒有時回傳空；設成「登入的人」看得到的不算（HM-04） | `TestRule_HM01_FeaturedSelection` |
| HM-02 | 我要處理的事只含本人的：該選取貨方式、有應補金額（扣掉已回報、待確認的）、要到超商系統填寫而還沒回報；團購或活動已封存的不列入 | `TestRule_HM02_TodosOnlyOwnAndActionable`、`TestRule_HM02_ArchivedEventIsNotListed` |
| HM-03 | GetMe 回報「是否經營任何團購或活動」：主辦人、系統管理員、任一個的創建者或管理員為真 | `TestRule_HM03_ManagesAnythingFlag` |
| HM-04 | 首頁的主打與列表（`GetHomeFeatured`、`ListGroupBuys`、`ListEvents`，連同列表的總數）只含設成「所有人」看得到的團購與活動，對任何呼叫者都一樣；設成「登入的人」的不出現，不論它的狀態，也不論呼叫者是訪客、成員、經營者或系統管理員。主打會跳過它去選下一個。不變的：經營者的列表（`ListManagerGroupBuys`、`ListManagerEvents`）、系統管理員的全部列表、我的訂單、我要處理的事（GB-25、EV-07；開發者 2026-12-19 決定） | `TestRule_HM04_SignedInNeverOnHome`、`TestRule_GB25_GroupBuyListsAndFeaturedLeaveOutSignedIn`、`TestRule_EV07_EventListsAndFeaturedLeaveOutSignedIn` |
| AN-01 | 公告的新增、修改、刪除限系統管理員 | `TestRule_AN01_AnnouncementsWritableBySysadminOnly` |
| AN-02 | 訪客可讀目前有效的公告：開始時間已到、結束時間未到或沒有；置頂在前，其餘依開始時間新到舊 | `TestRule_AN02_ActiveAnnouncementsOrder` |
| SA-01 | 系統管理員可列出與搜尋所有使用者；不提供刪除別人，刪除過自己的人不列出（AU-18） | `TestRule_SA01_ListAndSearchUsers` |
| SA-02 | 系統管理員可列出所有團購與活動，包含草稿與已封存 | `TestRule_SA02_SysadminSeesEverything` |
