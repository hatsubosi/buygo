# deploy — 本機的「與正式相同的組合」與正式環境

前半是本機的組合；正式環境的部署、備份、還原在〈[正式環境](#正式環境)〉。

| 檔案 | 用途 |
|---|---|
| `docker-compose.yml`、`Caddyfile` | 本機的組合（從原始碼建置） |
| `quadlet/`、`Caddyfile.prod` | 正式環境：Podman 由 systemd 管理的單元檔，拉已建好的映像；自動憑證 |
| `site.conf` | 兩邊共用的網站規則：路徑、標頭、請求大小上限 |
| `deploy.sh`、`check-settings.sh`、`backup.sh`、`restore.sh`、`restore-images.sh`、`prune-images.sh`、`status.sh`（共用 `lib.sh`） | 在主機上部署、只檢查 `.env`（〈[日常部署](#日常部署與退回上一版)〉）、備份、還原資料庫、還原圖片、清掉沒人用的圖片（〈[清掉沒人用的圖片](#清掉沒人用的圖片)〉）、一個指令看主機是否健康（〈[每週看一次](#每週看一次statussh)〉） |
| `ci-entry.sh` | GitHub 的部署金鑰在主機上唯一能執行的東西：只接受「部署某個版本，並指明兩個映像的 digest」，見〈[部署金鑰能做什麼](#部署金鑰能做什麼)〉 |
| `.env.example`、`.env.production.example` | 設定檔範本（本機、正式） |
| `firewall.sh`、`cloudflare-ips.txt` | 主機的防火牆，與 Cloudflare 位址清單的起始版本 |
| `cloudflare-ips-update.sh`、`cloudflare-ips-check.py`、`systemd/` | 主機每週以 root 更新 Cloudflare 的位址清單，見〈[Cloudflare 的位址](#cloudflare-的位址)〉 |
| `rehearsal/` | 在本機演練正式部署：起一台 AlmaLinux 主機並部署上去；`second-host.sh` 再演練還原到全新的主機 |
| `test-*.sh` | 腳本與 `site.conf` 的測試，不需要主機：`bash deploy/<檔名>`，各自測什麼寫在檔案開頭。`test-preview-page.sh` 要 Docker（`BUYGO_PREVIEW_PAGE` 可指定建置好的那一頁），`test-backup-ping.sh` 要 `python3` 與 `curl`，`test-cloudflare-ips.sh` 要 `python3`，`test-prune-wrapper.sh` 在 macOS 上要 `python3`。改到 `deploy/` 時 CI 會跑它們，連同所有腳本的語法檢查與 shellcheck（`.github/workflows/deploy-scripts.yml`） |

`docker-compose.yml` 一個指令跑起 PostgreSQL 19、API、反向代理（Caddy）與圖片用的物件儲存（SeaweedFS，代替正式環境的 R2）。
瀏覽器開的網站只有一個來源 `http://localhost:8000`：

| 路徑 | 去哪裡 |
|---|---|
| `/api/*` | API，**由反向代理去掉 `/api` 前綴**（API 本身把 Connect 服務掛在根路徑，例如 `/buygo.v1.GroupBuyService/ListGroupBuys`） |
| `/auth/*` | API，路徑不變 |
| `/images/*` | 圖片儲存，只讀、只認 API 給的檔名（正式環境用 R2 時沒有這一條） |
| 其他 | 前端的靜態檔；找不到的路徑回 `index.html`，讓前端路由處理 |

**連結預覽**：凡是以 `GET` 拿到 `index.html` 的頁面（首頁、前端路由、分享的連結）都經過 Caddy 的樣板填入 Open Graph 標籤（`site.conf`）。
網址是一筆團購或活動時（`/g/<uuid>`、`/g/<uuid>/p/…`、`/e/<uuid>`），Caddy 先問 API 的 `GET /preview/{g|e}/<uuid>?p=<商品>`（不帶 Cookie 與 Authorization；`p` 只有商品連結那一段是 uuid 時有值，訪客自己的查詢字串不帶過去），
API 給了標籤就填那一份，否則填通用的卡片（`BUYGO_SITE_ORIGIN` 底下的 `social-card.png`）。API 停掉或不回應時頁面照樣打得開：
分享的團購與活動連結送出磁碟上原本的 `index.html`（通用的標題與說明，沒有圖），其他頁面照常是通用的卡片。

選「反向代理去掉前綴」的原因：API 不需要知道自己被掛在哪裡；`ng serve` 的代理（`web/proxy.conf.json`）用同樣的規則，
開發與正式的網址一致。

## 啟動

```bash
cp deploy/.env.example deploy/.env      # 填 DB_PASSWORD 與 BUYGO_S3_SECRET_ACCESS_KEY
docker compose -f deploy/docker-compose.yml up --build -d
docker compose -f deploy/docker-compose.yml run --rm api seed   # 需要示範資料時
```

`seed` 用假登入的方式建立一位系統管理員（`admin`）、兩位主辦人（`organizer1`、`organizer2`）、五位使用者（`user1`–`user5`），
並印出各自的登入網址 `<BUYGO_SITE_ORIGIN>/auth/dev/login?name=<名稱>&role=<角色>`（網址一定要帶 `role`，假登入每次都會設定角色）。
這些網址只在 `APP_ENV=development` 且 `BUYGO_DEV_LOGIN=true` 時有用。重複執行不會重複建立資料。
`seed -reset` 先清空所有資料表（保留資料表結構與遷移紀錄）再重跑 seed，只在 `APP_ENV=development` 時允許，否則直接報錯：
`docker compose -f deploy/docker-compose.yml run --rm api seed -reset`（獨立的一組加上 `-p <名稱> --env-file <檔案>`）。
團購另外放了三張訂單：「日本零食團購」裡 `user2`、`user3`、`user4` 各一張，數量與下單時間都不同，其中 `user2` 已回報一筆待確認的轉帳付款。這些訂單也被推進到不同的到貨狀態（海鮮杯麵到貨不齊）、有一筆費用、`user3` 一筆加減項與兩個國內追蹤號碼（團購另有一個海外的）、`user4` 一筆已確認的現金付款，供 e2e 流程 2、3 使用。
公告放了三則：首頁看得到兩則（其中一則置頂），另一則一週後才開始，只有「系統管理 → 公告」看得到。
活動放了 organizer1 的「週末桌遊聚會」（報名中，入場、午餐便當、紀念骰子三個項目，其中紀念骰子名額 2 個已被報滿；兩級優惠：2 個項目折 50、3 個項目折 120），`user1`、`user2`、`user3` 各一筆報名，`user1` 的入場已有一位到場；`user4`、`user5` 沒有報名，供 e2e 流程 4 使用。

啟動順序：`db` 健康檢查通過 → `migrate`（`migrate up`，跑完就結束）；`storage` 健康檢查通過 → `storage-init`（跑完就結束）；
兩個都成功 → `api` → `proxy`。
`migrate` 失敗時 `api` 不會啟動，用 `docker compose -f deploy/docker-compose.yml logs migrate` 看原因。

2026-12-14 以前建立的本機資料庫：`migrate` 會停在 `relation "users" already exists`，要先 `docker compose -f deploy/docker-compose.yml down -v`（會刪掉這組的資料與圖片；獨立的一組加上 `-p <名稱> --env-file <檔案>`）再照上面啟動。

停止：`docker compose -f deploy/docker-compose.yml down`（資料留在 volume `buygo_db_data`；加 `-v` 會刪掉資料）。

## 本機的設定

- 密碼與金鑰只放在 `deploy/.env`，不進版控（根目錄 `.gitignore` 忽略 `.env`）。
- 對外的連接埠與設定檔都能換，預設值照上面：`BUYGO_SITE_PORT`（網站，8000）、`BUYGO_STORAGE_PORT`（物件儲存，8333）、
  `DB_PUBLISH_PORT`（給本機 `go run` 用的資料庫，5432）、`BUYGO_ENV_FILE`（`migrate`、`api` 讀的設定檔，`.env`）。
  改了網站連接埠，`BUYGO_SITE_ORIGIN` 要跟著改（登入回呼與來源檢查都用它）。
- 同一台機器再起一組獨立的組合（不碰 `deploy/.env`、不和預設那組搶連接埠與 volume）：另寫一份設定檔，
  裡面除了 `.env` 的項目再設上面四個變數（`BUYGO_ENV_FILE` 填這份檔案的絕對路徑），然後

  ```bash
  export BUYGO_ENV_FILE=/絕對路徑/other.env
  docker compose -p buygo-other --env-file "$BUYGO_ENV_FILE" -f deploy/docker-compose.yml up --build -d
  ```

  `-p` 讓容器與 volume 用另一個名字；`--env-file` 只決定 compose 檔裡 `${...}` 的值，`env_file` 讀哪份檔要靠 `BUYGO_ENV_FILE`。
  e2e 對它跑時把 `E2E_STACK_URL`、`E2E_DEV_URL` 都設成它的網址（例如 `http://localhost:18000`）。
- 預設時區：`.env` 裡設 `BUYGO_DEFAULT_TIME_ZONE`（IANA 名稱，例如 `Asia/Tokyo`），沒設是 `Asia/Taipei`。
  新活動一開始用這個時區；訪客的裝置時區和它不同時，畫面上的時間後面會加註「（GMT+9）」這類時差。
  名稱不存在（或寫 `Local`）時 API 不啟動。已經建好的活動不受影響，各自記著自己的時區。改了要重啟 `api`（`up -d api`）。
- compose 會替 `migrate` 與 `api` 設 `DB_HOST=db`、`DB_PORT=5432`（compose 網路裡的主機名稱），`.env` 裡不用寫。
- `api` 有設 `BUYGO_TRUSTED_PROXY=true`：前面剛好一層 Caddy，流量限制器取 `X-Forwarded-For` 最右邊的位址。
- 請求大小上限 1 MiB（OR-18）：Caddy 對 `/api/*`、`/auth/*` 的請求本文超過 1048576 位元組回 413；
  API 在每個 Connect handler 上也設 `connect.WithReadMaxBytes(1 << 20)`，超過回 `resource_exhausted`。
  唯一的例外是上傳圖片（`/api/buygo.v1.UploadService/*`）：兩層都是 14 MiB，剛好放得下用 JSON（base64）傳的 10 MiB 圖片。

## 圖片儲存（SeaweedFS）

- `storage` 是 S3 相容的 SeaweedFS（映像與 `api/internal/testutil/s3test` 相同），只在 `127.0.0.1:8333`（或 `BUYGO_STORAGE_PORT`）開放。
  它用 `.env` 的 `BUYGO_S3_ACCESS_KEY_ID`、`BUYGO_S3_SECRET_ACCESS_KEY` 當自己的金鑰，本機填什麼都可以。
- 只有 API 會寫入（compose 網路裡的 `storage:8333`）；瀏覽器從網站自己的網址讀圖片，`<BUYGO_SITE_ORIGIN>/images/<物件鍵>`，
  由 Caddy 向 `storage` 拿（`site.conf`）。正式環境[自己存圖片](#自己存圖片)時也是這樣。
- `storage-init` 每次啟動都會（重複執行也安全）：建立 `BUYGO_S3_BUCKET`，並開放任何人讀取物件。
- 圖片由 API 轉成 WebP 才存（`api/internal/adapter/webpconv`）。轉檔一次最多用約 240 MiB 記憶體，放不下的排隊；
  `api/Dockerfile` 的 `GOMEMLIMIT=512MiB` 讓 Go 早一點回收。正式環境的 API 另有 768 MiB 的硬上限，見〈[記憶體](#記憶體)〉。
- 圖片留在 volume `buygo_storage_data`。正式環境用 R2，見〈[正式環境](#正式環境)〉。

## 前端開發（`ng serve`）

資料庫照上面用 compose 跑（`db` 只在 `127.0.0.1:5432` 開放給本機），API 與前端在本機跑：

```bash
cd api && cp .env.example .env    # DB_PASSWORD 與 deploy/.env 相同
go run ./cmd/migrate up && go run ./cmd/server
cd web && npm start               # 另開一個終端機，在 repo 根目錄；http://localhost:4200，/api 與 /auth 轉到 localhost:8080
```

前端的 `apiUrl` 在所有環境都是 `/api`，所以瀏覽器永遠只對同一個來源發請求。

## 正式環境

一台 AlmaLinux 10 主機，用 Podman 跑三個容器：`buygo-db`（PostgreSQL 19）、`buygo-api`、`buygo-web`（Caddy 加上前端的靜態檔）。
圖片放在 R2；也可以[自己存圖片](#自己存圖片)，那會多一個容器 `buygo-storage`。

```
訪客 →（Cloudflare →）主機 80／443 → firewalld 轉到 8080／8443 → Podman → Caddy（容器內 80／443）→ API → 資料庫
```

- **不用 root**：容器屬於一般使用者 `deploy`，由這個使用者的 systemd 管理（Quadlet，單元檔在 `quadlet/`）。
  開了 linger，所以沒有人登入、主機重開之後也會自己跑起來；容器掛掉會自動重啟。
- **所有容器在同一個 pod**，共用網路，互相用 `127.0.0.1` 連。不能改成各自一個容器加自訂網路：不用 root 的 Podman 在自訂網路上
  會把連線來源換成它自己的位址，Caddy 就認不出連線是不是來自 Cloudflare（2026-12-17 在 Podman 6.1 上實測），流量限制也會把所有人算成同一個。
- **建議經過 Cloudflare 的代理，這時只有它連得進來**：防火牆的 80 與 443 只接受主機上 `/etc/buygo/cloudflare-ips.txt` 裡的位址。Caddy 也只相信這些位址說的訪客位址
  （`CF-Connecting-IP`），再把它交給 API 的流量限制器。主機每週自己更新這份清單，兩邊一起換，見〈[Cloudflare 的位址](#cloudflare-的位址)〉。
  不用 Cloudflare 也可以，見〈[不經過 Cloudflare](#不經過-cloudflare)〉。
- 映像由 GitHub Actions 的 `Images` 在每次推送到 `main` 後建置，推到 `ghcr.io/hatsubosi/buygo-api` 與 `ghcr.io/hatsubosi/buygo-web`，
  標籤是**完整的提交雜湊**（64 個字元：這個儲存庫的物件格式是 SHA-256），沒有 `latest`。
- 憑證由 Caddy 自動申請與更新（Let's Encrypt，從 80 埠驗證），`http://` 會轉到 `https://`。
- **健康檢查失敗就重啟**：API 的健康檢查（`/health`，5 秒一次，連續 12 次失敗：馬上答錯的約 1 分鐘，卡住不答的每次要等滿 5 秒逾時，約 2 分鐘）標為不健康之後，Podman 會把它殺掉
  （單元檔的 `HealthOnFailure=kill`），systemd 再把它啟動；不然卡住不結束的 API 會一直停在那裡。
  `/health` 會連一下資料庫，所以資料庫斷線超過約 1 分鐘時，API 也會被重啟（每次重啟都先等資料庫的健康檢查）。
  只有 API 這樣設：資料庫與圖片儲存的健康檢查用得上，但殺掉它們寫到一半的資料不一定安全，沒有把握所以不加；`buygo-web` 沒有健康檢查。
- `api` 只跑一份；要開多份見〈[API 開多份](#api-開多份)〉。
- **記憶體用完時倒下的只有出問題的那個容器**：主機有 swap，API、Caddy 與圖片儲存有硬上限，資料庫沒有上限但用量調小，見〈[記憶體](#記憶體)〉。
- 同一個 Caddy 可以再服務別的網域，設定放在 `/opt/buygo/sites/`，部署不會動它，見〈[同一個 Caddy 上的其他網站](#同一個-caddy-上的其他網站)〉。
- 主機上的檔案都在 `/opt/buygo/deploy/`（`ci-entry.sh`、部署金鑰那一行與單元檔寫死這個路徑）：單元檔、腳本、`.env`，以及執行時產生的
  `env/`（從 `.env` 分給各容器的設定）、`deployed.log`、`backup.log`、`cloudflare-ips.log`、`prune.log`、`prune-hold`（只在還原過資料庫之後有）、`.ops.lock`。單元檔與腳本是部署時從那個版本的 `buygo-web` 映像拿出來的
  （`proxy.Dockerfile` 把它們放在映像的 `/buygo/deploy/`，Caddy 不會用到）；只有 `ci-entry.sh` 由管理者另外放。
- 屬於 root、`deploy` 改不了的：`/usr/local/lib/buygo/` 的 `firewall.sh`、`cloudflare-ips-update.sh`、`cloudflare-ips-check.py`；
  `/etc/buygo/cloudflare-ips.txt`（Cloudflare 的位址清單）；`/etc/systemd/system/buygo-cloudflare-ips.*`。都由管理者照清單第 4 節放上去，部署不會碰。
- `/opt/buygo/deploy/ci-entry.sh` 也屬於 root、由管理者放，部署不會換掉它；但它所在的資料夾屬於 `deploy`，所以 `deploy` 改不了它的內容，卻能用另一個檔案把它換掉
  （`mv`）。它不是用來防 `deploy` 的，見〈[部署金鑰能做什麼](#部署金鑰能做什麼)〉的「它擋不住的」。

### 正式環境的 `.env`

範本是 `.env.production.example`，放在主機的 `/opt/buygo/deploy/.env`，權限 `600`。各變數的意思以 A-13 的表為準
（`docs/algorithms.md`）。

| 變數 | 用途 |
|---|---|
| `APP_ENV` | 固定是 `production` |
| `BUYGO_SITE_ORIGIN` | 網站網址 `https://<網域>`，結尾沒有斜線；也是 Caddy 申請憑證的網域 |
| `BUYGO_CONTACT_URL` | 訪客怎麼聯絡你：表單或社群頁的 `https` 網址，公開顯示在隱私權政策與服務條款 |
| `BUYGO_COOKIE_KEY` | 簽登入流程 cookie 的金鑰（`openssl rand -base64 32`） |
| `DB_USER`、`DB_NAME`、`DB_PASSWORD`、`DB_SSLMODE` | 資料庫；密碼只在第一次建立資料庫時生效 |
| `BUYGO_S3_ENDPOINT` | R2 的端點 `https://<帳號 ID>.r2.cloudflarestorage.com`；圖片與備份共用 |
| `BUYGO_S3_REGION` | R2 不用設（沒設是 `auto`）；別家需要指定區域時填 |
| `BUYGO_S3_BUCKET`、`BUYGO_S3_ACCESS_KEY_ID`、`BUYGO_S3_SECRET_ACCESS_KEY` | 圖片桶，與只能讀寫這個桶的金鑰 |
| `BUYGO_IMAGE_PUBLIC_BASE_URL` | 圖片桶自訂網域的網址，結尾沒有斜線；一定要 `https` |
| `BUYGO_BACKUP_S3_ENDPOINT`、`BUYGO_BACKUP_S3_REGION` | 選填：備份桶的端點與區域，沒設就和圖片的相同。[自己存圖片](#自己存圖片)時端點必填 |
| `BUYGO_BACKUP_S3_BUCKET`、`BUYGO_BACKUP_S3_ACCESS_KEY_ID`、`BUYGO_BACKUP_S3_SECRET_ACCESS_KEY` | 備份桶與它自己的金鑰；只有 `backup.sh` 用，不會傳進 `api` |
| `BUYGO_BACKUP_PING_URL` | 選填：備份完成通知的網址（Healthchecks 這類「沒收到就通知你」的服務給的），只有 `backup.sh` 用，不會傳進 `api`。見〈[備份與還原](#備份與還原)〉 |
| `BUYGO_DISCORD_CLIENT_*`、`BUYGO_LINE_CLIENT_*`、`BUYGO_GOOGLE_CLIENT_*` | 三家登入的 ID 與密鑰；回呼網址是 `<BUYGO_SITE_ORIGIN>/auth/<discord｜line｜google>/callback` |
| `BUYGO_SMTP_HOST`、`BUYGO_SMTP_PORT`、`BUYGO_SMTP_USERNAME`、`BUYGO_SMTP_PASSWORD`、`BUYGO_MAIL_FROM` | 寄通知信的郵件服務與寄件人；五個一起填或都不填（都不填就不寄信）。見〈[寄通知信](#寄通知信)〉 |
| `BUYGO_MAIL_DAILY_LIMIT` | 選填；24 小時內最多寄幾封，沒設或 0 是不限 |
| `BUYGO_DISCORD_WEBHOOKS` | 選填；`true` 時團購與活動可以各設一個 Discord 頻道的 webhook，開放、快截止、已截止、到貨時發一則訊息；沒設就關 |
| `BUYGO_DEFAULT_TIME_ZONE`、`BUYGO_DB_LOG_LEVEL`、`BUYGO_IMAGE_REGISTRY` | 選填；最後一個是映像從哪裡拉，沒設是 `ghcr.io/hatsubosi` |
| `DB_MAX_OPEN_CONNS` | 選填；一份 API 最多開幾個資料庫連線（1 到 100，沒設是 20）。資料庫總共只收 40 個，要改先看〈[記憶體](#記憶體)〉 |
| `RATE_LIMIT_RPS`、`RATE_LIMIT_BURST` | 選填；每個來源位址的流量限制，沒設是每秒 100 與瞬間 200；填了要大於 0（`BURST` 是整數） |

不要設 `BUYGO_DEV_LOGIN` 與 `BUYGO_DISCORD_WEBHOOK_BASE`（只給開發用：`BUYGO_DEV_LOGIN` 設成 `true`、或 `BUYGO_DISCORD_WEBHOOK_BASE` 有值時，API 會拒絕啟動）。值照字面使用：不要加引號（腳本會拒絕），後面也不要接註解。
`.env` 的每一行要不是空行或 `#` 開頭的註解，就是大寫名稱加 `=`；名稱不在上表（例如打錯 `BUYGO_DISCORD_CLIENT_SECERT`）、前面多了空白或 `export`、行尾是 Windows 換行，部署與 `check-settings.sh` 都會拒絕，並說是第幾行。

#### 寄通知信

向任何提供 SMTP 的郵件服務申請帳號（由你自己申請），照服務的說明填上面那幾個變數。只有 465 是從一開始就用 TLS；其他連接埠（包括別家的 TLS 專用埠）一律走 STARTTLS，沒有就不寄。登入只用 `AUTH PLAIN`，只提供 `LOGIN` 的服務不能用。寄件網域的 SPF、DKIM 照郵件服務的說明設定，不然信容易被當垃圾信。

`BUYGO_MAIL_DAILY_LIMIT` 照服務的每日額度填。額度裡留一成（至少 5 封）給確認信，確認信最多用一半；快截止的提醒也最多用一半；沒設額度時確認信 24 小時最多 100 封。只有對方可能收到的信才算。額度用完的信會等到有額度再寄；
等超過 3 天就放棄，API 的紀錄會有一行警告和封數。例如一次通知 500 人、額度 100，要寄五天以上，後面的人會收不到：要嘛調高額度，要嘛接受。

確認信另有上限：同一個信箱 24 小時 3 封、同一位使用者 5 封（換用他的另一個登入方式、刪除自己再登入都算同一位）。代價是有心人可以替別人的信箱把當天的 3 封用完，那個人當天收不到確認信；這是不讓本站被拿來轟炸信箱的代價，隔天就能再要。

GitHub 儲存庫的 Actions secrets（只給「Deploy」用，備份金鑰不放這裡）：

| 名稱 | 內容 |
|---|---|
| `DEPLOY_SSH_TARGET` | `deploy@<主機 IP>`（經過 Cloudflare 時網域連不到主機的 SSH） |
| `DEPLOY_SSH_KEY` | 部署專用的 SSH 私鑰，只能部署（下一節） |
| `DEPLOY_KNOWN_HOSTS` | 主機的公鑰，`ssh-keyscan <主機 IP>` 的輸出（先在主機上核對指紋） |

### 部署金鑰能做什麼

GitHub 裡的私鑰沒有密碼，偷到 secret 的人（被盜的 GitHub 帳號、被動過手腳的 action）就拿到它。所以它在主機上只能做一件事。
`deploy` 的 `~/.ssh/authorized_keys` 裡它那一行是

```
restrict,command="/opt/buygo/deploy/ci-entry.sh" ssh-ed25519 AAAA…
```

`restrict` 關掉終端機、轉送埠與 agent、`~/.ssh/rc`；`command=` 讓 sshd 不管對方要求什麼，都只執行 `ci-entry.sh`。它只接受一種要求：
`deploy <完整提交雜湊> <web 的 digest> <api 的 digest>`（雜湊是 64 個小寫的十六進位字元；digest 是 `sha256:` 加 64 個小寫的十六進位字元；
各以一個空格隔開，前後沒有別的），而且標準輸入要是空的（`ssh -n`）。別的都以結束碼 2 拒絕，
並記進主機的系統紀錄（`journalctl -t buygo-ci-entry`）。**沒有 digest 的 `deploy <雜湊>` 也被拒絕**（訊息是 `the request has no image digests`），不會退回只靠標籤。
要求裡的字不會進到 shell、`eval` 或檔案。

標籤可以被移動或重新推上去，主機光靠標籤分不出拉到的是不是 CI 建好、測過的那一份；digest 指的是一份確切的映像。
`images.yml` 推完兩個映像後，把登錄庫回報的 digest 放進工作的輸出與那次執行的 artifact `digests-<雜湊>`（保留 90 天）；
`deploy.yml` 的 `digests` 工作從「該提交在 main 上成功的那次 Images 執行」讀回來，檢查格式，再由 `deploy` 工作放進要求。
找不到那次執行或 artifact（超過 90 天）時 Deploy 停在這一步，不會改成靠標籤部署；要退回那麼早的版本走在主機上的那一條路（見〈[日常部署與退回上一版](#日常部署與退回上一版)〉）。
接受之後 `ci-entry.sh`：

1. 用 digest 拉那個版本的 `buygo-web` 映像（`buygo-web@sha256:…`，從 `.env` 的 `BUYGO_IMAGE_REGISTRY`，沒設是 `ghcr.io/hatsubosi`）。拉不到就停，記進 `deployed.log`，什麼都沒變。
2. 把映像裡的 `/buygo/deploy/` 複製出來（不執行映像），逐項檢查：只能是普通檔案與資料夾，名稱只能是那幾支腳本、`cloudflare-ips.txt`
   與 `quadlet/<小寫名稱>.container`／`.pod`，每個只出現一次，全部要有，總共不超過 1 MiB；解開之後再檢查一次。不對就停，什麼都沒換。
3. 換上這些檔案（`ci-entry.sh` 本身除外：版本裡的那份和主機上的不同時，只印出提醒），然後執行 `deploy.sh <雜湊> <web 的 digest> <api 的 digest>`，
   輸出與結束碼傳回 GitHub。同一時間只跑一個部署。

所以**偷到這把金鑰的人**：

- **不能**登入、執行任何指令、讀 `.env`（資料庫密碼、cookie 金鑰、登入的密鑰、備份金鑰）、讀寫或刪除備份、碰資料庫、轉送埠、用 scp 或 sftp 傳檔。
  這些在演練裡逐項試過（〈[在本機演練](#在本機演練)〉）。
- **不能**換上自己寫的腳本：主機上執行的腳本（部署時的 `deploy.sh`、每晚的 `backup.sh`）只來自映像，而它不能指定映像從哪裡拉。
- **還是能**部署映像倉庫裡**任何一個**已經有映像的版本，不經過 Deploy 的檢查（在 `main` 上、端對端通過）。也就是可以換回有已知問題的舊版，
  或一直重新部署，每次網站中斷幾秒。比這個改動更早的版本的映像裡沒有腳本，會被拒絕。
- **還是看得到**部署的輸出：網站網址、版本、失敗時容器最後幾行的紀錄。

它擋不住的：

- **能推映像到 `ghcr.io/hatsubosi` 的人**（GitHub 帳號、或推到 `main` 的程式碼經過 `Images`）本來就能決定網站跑什麼程式；
  他的映像被部署時，裡面的腳本也會以 `deploy` 的身分在主機上執行。這和以前一樣，要靠保護 GitHub 帳號與 `main`。
- **已經能以 `deploy` 身分執行程式的人**可以改 `authorized_keys`，把限制拿掉：它和 `/opt/buygo/deploy/` 都屬於 `deploy`。
  `ci-entry.sh` 屬於 root，只是讓部署本身不會換掉它；資料夾是 `deploy` 的，以 `deploy` 身分執行的程式照樣能用 `mv` 把它換成別的檔案。

`ci-entry.sh` 由管理者放到主機（[launch-checklist.md](launch-checklist.md) 第 4 節）。之後它改了，部署會印出
`NOTE: this version's ci-entry.sh differs …`；管理者照同一步再放一次（從那個版本的原始碼）：

```bash
scp deploy/ci-entry.sh <管理者>@<主機 IP>:                                         # 你的電腦，在 repo 根目錄
sudo install -m 755 -o root -g root ~/ci-entry.sh /opt/buygo/deploy/ci-entry.sh     # 主機（管理者）
```

主機上要多一支腳本時，三個地方一起改：`proxy.Dockerfile` 的 `COPY`、`ci-entry.sh` 的 `FILES`（`test-ci-entry.sh` 檢查這兩處一致），然後照上面重放 `ci-entry.sh`；
新的單元檔只要放進 `quadlet/`，名稱合規則就會跟著部署。
注意順序：主機上舊的 `ci-entry.sh` 不認得新的檔名，會以 `unexpected member: - deploy/<新檔名>` 拒絕那個版本，部署不會做任何事；所以加了腳本的那個版本（`check-settings.sh`、`prune-images.sh` 就是）要先重放 `ci-entry.sh`，才能第一次部署它。

### 兩個 R2 儲存桶

- **圖片桶**：接自訂網域供公開讀取。圖片由 API 寫入，瀏覽器不會直接上傳，所以不用設跨來源規則（CORS）。
- **備份桶**：私有，不開公開讀取、不接自訂網域。備份裡有收件人的姓名、電話與地址，**絕對不要和圖片放同一個桶**。
  **不要**在 Settings → Object Lifecycle Rules 加「到期就刪除」的規則：規則不看備份有沒有成功，備份停了兩週，它會把最後幾份好的也刪光。
  舊備份由 `backup.sh` 刪，只在這一次的備份上傳成功之後，刪掉名字裡的時間早於 14 天前的 `buygo-<時間>.dump`；其他物件（例如 `images/`）不動。
- 兩把金鑰都選「Object Read & Write」並各自只限定一個桶。R2 沒有「只能寫」的權限
  （[官方說明](https://developers.cloudflare.com/r2/api/tokens/)），所以主機上的備份金鑰也能讀取與刪除備份桶裡的檔案。

### 第一次部署

從買網域、開帳號到上線後確認的完整清單在 [launch-checklist.md](launch-checklist.md)，照它做；這裡只說明主機上各部分為什麼這樣設。

- 使用者 `deploy` 是一般帳號，沒有 sudo。`loginctl enable-linger deploy` 讓它的 systemd 在開機時啟動。
- **你自己要以 `deploy` 做事時**（改 `.env`、`crontab -e`、跑 `backup.sh`、`restore.sh`、看紀錄），用管理者登入，再
  `sudo -iu deploy`。這樣 `systemctl --user` 與 Podman 都能用（`XDG_RUNTIME_DIR` 已經設好，2026-12-18 在演練的 AlmaLinux 10 上確認）。
  GitHub 的部署金鑰做不到這些，見〈[部署金鑰能做什麼](#部署金鑰能做什麼)〉。`machinectl shell` 要另裝 `systemd-container`，清單沒有裝，不用它。
- `firewall.sh` 由有 sudo 的管理者執行，放在屬於 root 的 `/usr/local/lib/buygo/`，**不要**從 `/opt/buygo/deploy/` 執行：那裡的檔案 `deploy` 改得了。
  一般使用者不能開 1024 以下的埠，所以 Podman 用 8080 與 8443，由防火牆轉過去；這兩個埠本身從外面連不到。
- 映像是公開的，主機不用登入就能拉。自己改過、放在私有套件的話，`deploy` 要先 `podman login ghcr.io`（`sudo -iu deploy` 之後），密碼填只有 `read:packages` 權限的 classic token（ghcr.io 只接受 classic）。
  要加 `--authfile ~/.config/containers/auth.json`，登入才會留到重開機之後。
- 部署由 GitHub 的 Actions → Deploy → Run workflow 執行，填入 `main` 上的完整提交雜湊。它會確認這個提交在 `main` 上、
  對同一個提交跑完端對端流程，然後用部署金鑰送出 `deploy <雜湊> <web 的 digest> <api 的 digest>`（digest 是那個提交的 Images 執行推上去的）；主機上的 `ci-entry.sh` 從那個版本的映像換上單元檔與腳本，執行 `deploy.sh <雜湊> <digest> <digest>`。
- 把自己升成系統管理員：`podman exec buygo-api admin promote <使用者 ID>`。
- 備份用 `deploy` 的 crontab，時間是主機的時區：

  ```
  15 19 * * * /opt/buygo/deploy/backup.sh >> /opt/buygo/deploy/backup.log 2>&1
  ```

### 日常部署與退回上一版

`deploy.sh` 不拿備份、還原與清圖片共用的鎖，所以還原進行中不要部署。

等 `Images` 把映像推上去之後，一樣用 Actions 的 Deploy。`deploy.sh` 依序做：

1. 檢查 `.env` 的每一行（見〈[正式環境的 `.env`](#正式環境的-env)〉）。有問題就停，什麼都沒變。
2. 拉映像（[自己存圖片](#自己存圖片)時多兩個）。API 與 web 兩個**用要求裡的 digest 拉**（`<映像>@sha256:…`），再讀登錄庫裡標籤 `<雜湊>` 現在指到哪一份，
   必須就是那個 digest：標籤在 CI 建好之後被移動或重新推過，就在這裡停，什麼都沒變，印出
   `the tag <映像>:<雜湊> is sha256:<登錄庫現在的> in the registry, not sha256:<CI 建的> (the digest CI built); …`，記進 `deployed.log`。
   通過之後本機的 `<映像>:<雜湊>` 一定是那個 digest 的映像，單元檔與 `podman run` 用的標籤因此跑的就是 CI 建的那一份。失敗就停，什麼都沒變。
3. 把各容器的新設定寫在旁邊（`env/next/`），讓**新版的 API 映像**用「它的容器會拿到的那份檔案」跑 `admin check-config`（沒有網路、沒有 volume，不連資料庫，什麼都不啟動）。
   設定有錯就停：印出每一個錯，一行一個，說明什麼都沒變、網站還在跑原來的版本，臨時檔刪掉，結束碼不是 0。**這一步以前沒有**：打錯 `.env` 時，API 到重啟才起不來，網站就中斷，直到有人看紀錄、改好再部署。
4. `migrate up`。失敗就停，**不重啟**，舊版與它的設定都不動。
5. 換上新的設定與單元檔，重啟 `buygo-api` 與 `buygo-web`（`buygo-storage` 只有在它的單元檔或金鑰有變時才重啟），等 API 的健康檢查通過。換的時候網站會中斷幾秒。
   資料庫只有在它的單元檔或 pod 有變時才重啟。
6. 在主機上經過 Caddy（8443）檢查首頁與 `/auth/providers`（含憑證），並確認 `"dev_login":false`。

部署後再從自己的電腦跑一次上線檢查（`web/e2e/smoke.spec.ts`，不登入、不寫入資料）：`cd web && SITE_PROXY=cloudflare BASE_URL=https://<網域> npm run e2e`（不經過 Cloudflare 就拿掉 `SITE_PROXY`）。

每次的結果記在 `deployed.log`：拉完映像後一行 `<時間> <雜湊> pulled <映像>@<digest> …`，接著一行 `<時間> <雜湊> digests web=<digest> api=<digest>`，最後一行 `<時間> <雜湊> ok` 或 `failed: …`。
`pulled` 那一行記下這次拉到的每個映像的內容摘要（digest）：之後能確切知道當時跑的是哪一份映像，標籤哪天被換掉也看得出來，
要拿回那一份可以 `podman pull <映像>@<digest>`。API 與 web 的 digest 是上面比對過的（和 CI 建的相同）；資料庫與圖片儲存的映像只是記錄，沒有任何腳本拿它和什麼比對。
`digests` 那一行只在 API 與 web 都比對通過之後才寫，是退回時用的（下面）。
失敗時會印出上一個成功的標籤；**退回上一版就是用那個標籤再跑一次**。有兩條路，**能退多遠不一樣**：

- **Actions 的 Deploy**（連那一版的腳本與單元檔一起換回去；用那個提交的 Images 執行留下的 digest，所以那次執行的 artifact 還在，90 天內）：只有那一版的 `buygo-web` 映像帶著主機上的 `ci-entry.sh` 現在要求的每一個檔案才行。
  **比設定檢查（`check-settings.sh`）或圖片清除（`prune-images.sh`）還早的版本不行**（訊息列出缺的那一個檔案）：Deploy 被拒絕、工作標為失敗，Actions 的紀錄與 `deployed.log` 的最後一行是
  `failed: the files in <映像>: missing: deploy/check-settings.sh (nothing was changed)`，結束碼 1。網站與主機上的檔案都沒有動，還是原來那一版。
  看到這一行就是這個情形：改走下一條路。
- **在主機上**（`sudo -iu deploy`），用主機現在的腳本與單元檔，只換映像：

  ```bash
  /opt/buygo/deploy/deploy.sh <要退回的完整雜湊>
  ```

  這條路不經過 `ci-entry.sh`，所以不必帶 digest，**也是唯一可以只給標籤的路**（只有登入主機的人走得到，部署金鑰做不到）：
  `deploy.sh` 在 `deployed.log` 找這一版最近一次的 `digests` 行，**用那兩個 digest 拉**並照上面比對，所以退回的仍然是當時部署過的那一份映像；
  標籤此後被動過就停，什麼都沒變。`deployed.log` 沒有那一行（這個功能之前部署的版本、或從沒部署過的版本）時印
  `NOTE: deployed.log has no image digests for <雜湊>; pulling it by its tag, which is not checked against anything.`，照舊靠標籤拉。
  要明確指定也可以多給兩個參數：`deploy.sh <雜湊> <web 的 digest> <api 的 digest>`。
  比設定檢查早的版本也行：`deploy.sh` 印 `NOTE: this version has no settings check; going on without it.`，照舊往下做；主機上的腳本（`status.sh` 等）不會被舊版的換掉。
  2026-12-18 在演練用 `032b3de`（設定檢查之前）試過：結束碼 0，網站回 200，`status.sh` 最後一行是 `all ok`，`deployed version` 是那一版。
  不過這一版的單元檔不會裝回來：單元檔是主機現在的。

第 5、6 步失敗時新版已經換上去，要自己決定退回或修設定。被 Deploy 拒絕的那一次會讓 `status.sh` 的 `deployed version` 停在 ATTENTION（寫的是最後一次部署失敗，網站還是原來那一版），直到下一次部署成功，不論是走哪一條路。

**資料庫不跟著退**：`deploy.sh` 不會跑 `migrate down`（只有 `migrate up`），所以退回之後，舊版的程式面對的是新版的資料表結構。
專案只規定已提交的遷移不改、新的遷移保留資料；**舊程式能不能照常用新的結構，沒有用真的資料試過**（演練的資料庫是空的），這裡不保證。
所以：從現在這一版到要退回的那一版之間，只要有提交動過 `api/migrations/`（`git log <要退回的雜湊>..<現在的雜湊> -- api/migrations`），退回到它之前就**不支援**，除非先還原備份
（〈[備份與還原](#備份與還原)〉；備份之後的資料會不見）。沒有動過遷移的版本之間，退回只是換映像。
加上連結預覽的那個遷移（`00032_image_previews.sql`）也一樣：退回到它之前**不支援**，除非先還原備份。

`.env` 改了之後也是用同一個標籤再跑一次 `deploy.sh`。**改完 `.env`、挑時間部署之前，先檢查**（`sudo -iu deploy`；它什麼都不改，也不留檔案）：

```bash
/opt/buygo/deploy/check-settings.sh
```

它用現在跑的版本（`deployed.log` 最後一個 `ok`）的映像，也可以在後面加完整的提交雜湊，改用那一版的。全部沒問題時印出 `settings ok`，
接著幾行說明開了什麼（環境、網站網址、哪些登入方式、圖片儲存、資料庫連線數、有沒有代理、寄信、Discord 頻道；不印任何密鑰）；有問題就一行一個全部列出，結束碼 1。
被拒絕時（不論是這個指令，還是 Deploy 的那次工作：Actions 的紀錄裡看得到同樣的幾行，工作標為失敗）：照那幾行改 `.env`，再跑一次 `check-settings.sh`，印出 `settings ok` 再部署。
網站沒有受影響。`check-settings.sh` 不寫任何紀錄。被拒絕的是部署（`deploy.sh`）時看它停在哪一步。值帶了引號（`lib.sh` 一載入就查），或 `require_settings` 要的六個設定少了一個（`need` 遇到第一個缺的就停，只印那一個）：
腳本在碰 `deployed.log` 之前結束，紀錄裡沒有這一次。之後的兩步，`.env` 的行不合格式、或 API 的檢查（`admin check-config`）不過，`deployed.log` 多一行 `<雜湊> failed: the lines in .env were refused …` 或
`<雜湊> failed: the settings in .env were refused …`，這時 `status.sh` 的 `deployed version` 在下一次部署成功之前會是 ATTENTION
（寫的是最後一次部署失敗，網站還是原來那一版）：這是對的，因為新的設定還沒有生效。
**它查不出的**：格式正確、但其實不對的值（打錯的密鑰、不存在的桶、與資料庫不符的密碼、沒有開通的登入應用程式）。它們要到網站真的用到時才看得出來。
退回到沒有這個檢查的舊版時，`deploy.sh` 會印 `NOTE: this version has no settings check` 並照舊往下做。

看狀況（管理者登入後 `sudo -iu deploy`）：

```bash
podman ps
```

```bash
podman logs --tail 100 buygo-api
```

```bash
systemctl --user status 'buygo*'
```

- `buygo-api` 的紀錄每分鐘重複 `Settling bundles failed`，訊息裡是同一個團購與套組 ID：那一套的資料壞了（主人沒有訂單，或認領超過每套的數量）。這個團購整批不會結算，手動截止與封存也會失敗，直到把那一套改正。
- 全部停掉、全部啟動：`systemctl --user stop buygo-pod`、`systemctl --user start buygo-pod`。不要用 `podman stop`，systemd 會再把它啟動。
- PostgreSQL 的小版更新：`deploy.sh` 每次都會拉新的映像，但資料庫不會因此重啟；`systemctl --user restart buygo-pod` 或主機重開之後才換上。
- 舊版的映像會一直留在主機上，磁碟不夠時刪掉 30 天前的：`podman image prune -a --filter until=720h`。`-a` 會連沒有容器在用的其他映像一起刪（`until` 比的是映像建立的時間），腳本用的 aws-cli 映像可能在內；刪掉之後到下一次備份把它拉回來之前，`status.sh` 的 `pictures stored` 是 ATTENTION。
- **每週**跑一次 `/opt/buygo/deploy/status.sh`，要印出 `all ok`（〈[每週看一次](#每週看一次statussh)〉）。每個月再多做一件事：手動看備份桶（〈[備份與還原](#備份與還原)〉）。

### 每週看一次：`status.sh`

沒有另外的通知服務（2026-12-18 決定先不加），所以出了問題只有自己去看才知道。`status.sh` 把要看的東西收成一個指令，**每週跑一次**
（管理者登入後 `sudo -iu deploy`）：

```bash
/opt/buygo/deploy/status.sh
```

它只讀不寫：不改任何東西、不用 root、不印出 `.env` 的任何值（只有網站網址）。每一項標 `OK` 或 `ATTENTION`，最後一行是 `all ok`（結束狀態 0）
或 `ATTENTION: <n> item(s)`（結束狀態 1），所以日後加通知時可以直接呼叫它。`INFO` 的那一行（記憶體與 swap）只是讓你看一眼，不判斷。

| 項目 | 看什麼 | 什麼時候 ATTENTION |
|---|---|---|
| `deployed version` | `deployed.log` 最後一個 `ok` 的版本與時間 | 沒有成功的部署，或最後一次部署失敗了 |
| `last backup` | `backup.log` 最後一個 `backup ok:` 的備份名稱與距今多久 | 沒有，或超過 36 小時 |
| `backup failures` | 14 天內 `backup FAILED` 與 `clean-up of old backups FAILED` 的行數 | 大於 0（14 天後自己消失；原因看 `backup.log`） |
| `pictures clean-up` | `prune.log` 的最後一行（`prune-images.sh` 上一次什麼時候跑、結果）與 `prune-hold`。沒跑過寫 `never run`（`INFO`） | 最後一次結束狀態不是 0，或還原資料庫之後還沒有成功的 `--apply`（跑 `prune-images.sh --apply`） |
| `Cloudflare addresses` | `cloudflare-ips.log` 的最後一行與距今多久 | 最後是 `failed` 或 `refused`，沒有紀錄，或 `unchanged`／`changed` 超過 9 天沒有新的一行 |
| `container` | `podman ps`：`buygo-db`、`buygo-api`、`buygo-web`（自己存圖片時加 `buygo-storage`）有沒有在跑、健康檢查 | 不在、不是 `Up`、`unhealthy` 或 `starting` |
| `unit` | `systemctl --user` 的 `ActiveState` 與 `NRestarts`（`buygo-pod`、各容器的單元） | 不是 `active`，或重啟次數大於 0 |
| `disk` | `/opt/buygo` 與 Podman 的 volume 所在的檔案系統用了幾 % | 80% 以上 |
| `pictures stored` | 圖片桶裡有幾個物件、共多大（用 `backup.sh` 同一個 aws-cli 映像、圖片桶自己的 `BUYGO_S3_*` 設定列出；滿 60 秒就停掉那個容器，再多花不到一兩秒收掉它，不會等到 aws-cli 自己放棄） | 5 GB 或 20,000 個物件以上；列不出來（沒網路、金鑰或桶不對、映像還沒拉過、超過 60 秒）時也是，行裡用幾個字說原因，不印任何密鑰或桶名 |
| `preview tags` | 打網站的首頁，看 HTML 裡有沒有 `og:image`、網址在 `BUYGO_SITE_ORIGIN` 底下（連結預覽的樣板有沒有套用；手動看：`curl -s https://<網域>/ \| grep og:image`） | 沒有（樣板失敗時 Caddy 只用 DEBUG 記錄）；首頁拿不到或回的不是 200 時也是，行裡寫的是拿不到或那個狀態碼 |
| `site` | 用網站的網址（`BUYGO_SITE_ORIGIN`）打 `/api/health`（反向代理去掉 `/api`，到 API 的 `/health`，`site.conf`），要回 200 | 不是 200 |
| `certificate` | Caddy 的憑證（在這台主機上連 8443，用網站的網域）還剩幾天 | 不到 14 天，或讀不到。網站網址不是 https 時沒有這一項 |

幾件要知道的事：

- **重啟次數大於 0 不正常**（`NRestarts` 的意思見〈[記憶體](#記憶體)〉）：部署會重啟 `buygo-api` 與 `buygo-web`，重啟之後從 0 算，所以部署之後看到大於 0，
  是它又自己重啟過了（被記憶體上限殺掉、健康檢查失敗、當掉）。原因在那一節的 `journalctl --user -u buygo-api --since -30d | grep -E 'OOM killer|restart counter'`。
  沒有人手動重啟、也沒有重開機卻看到大於 0，就是出過事，ATTENTION 會一直在，直到下一次部署或重啟把它歸零；歸零之前先看過原因。
- **`pictures stored` 是怎麼來的、到了怎麼辦**：圖片上傳之後不會自己被刪。換掉封面、刪掉團購或商品，原來的圖片還留在桶裡（網址知道的人仍讀得到），
  所以沒有清的話數字只會增加。每張封面在桶裡是兩個物件（原圖與連結預覽用的 JPEG 副本）。R2 免費額度是 10 GB，這裡在 5 GB 就提醒，留出時間。**到了 ATTENTION 沒有東西壞了、也沒有東西會丟**：多放的圖片只多花一點儲存費
  （超過免費額度之後，R2 每 GB 每月約 0.0185 美元，[官方價目](https://developers.cloudflare.com/r2/pricing/)，2026-12-18 讀到的），等一下沒關係。
  要清就照〈[清掉沒人用的圖片](#清掉沒人用的圖片)〉做；不要自己進桶裡刪（不知道哪些還有資料引用）。搬進 `trash/` 的圖片仍算在這個數字裡，真的刪掉之後才會下降。
  每週列一次的費用可以忽略：每 1,000 個物件約一個請求（S3 的規則，R2 的頁大小沒有查證），2 萬個物件約 20 個，遠低於 R2 每月免費的 100 萬個 Class A 請求。
- **憑證看的是 Caddy 自己的**，不是 Cloudflare 的：經過 Cloudflare 時外面看到的是 Cloudflare 的憑證，它自己會續。Caddy 續不成時，主機上這張到期，
  Cloudflare 的「完全（嚴格）」就連不上來源。
- **Cloudflare 的位址那一項只看紀錄**：防火牆是不是 `cloudflare` 模式，要 root 才查得到，`status.sh` 不用 root。所以不用另外判斷：最後一行是 `skipped`
  （防火牆不在 `cloudflare` 模式，例如[不經過 Cloudflare](#不經過-cloudflare)）時不看它多久沒跑；其他結果超過 9 天（每週一次，加兩天的餘裕）沒有新的一行就 ATTENTION。
- **第一天**：部署之後、第一次備份之前，`last backup` 會是 `ATTENTION`（沒有備份），圖片放 R2 時 `pictures stored` 也是（aws-cli 映像由第一次備份拉下來），這不是故障；清單第 9 節手動跑完第一次備份就會變成 `OK`。
  第一次手動跑 Cloudflare 位址更新（清單第 8 節）之前，`Cloudflare addresses` 也是沒有紀錄。照清單做完這兩步，之後第一次跑就是 `all ok`。
- **它的限制**：主機掛了，它就跑不了，**沒有任何東西會通知你**，除非你去看。它也**看不到備份桶**：它只看 `backup.log` 說了什麼。
  所以每個月仍要手動對一次桶（〈[備份與還原](#備份與還原)〉）：`backup.log` 說 ok、桶裡卻沒有那個檔案，只有這樣才看得出來。
- 它不能代替上線後的檢查，也不測登入、不測圖片上傳。

### 備份與還原

`backup.sh` 匯出整個資料庫（`pg_dump` 的 custom 格式，本身已壓縮），先完整存成暫存檔並確認讀得出來，再上傳成
`buygo-<UTC 時間>.dump`。任何一步失敗都會以非 0 結束，並在 `backup.log` 留下 `backup FAILED`，這時**什麼也不刪**。
上傳成功之後，才刪掉 14 天前的舊備份（保留約 14 天，隱私權政策這樣寫）；做完在 `backup.log` 留下 `clean-up of old backups ok`，列出或刪除失敗時備份仍算完成，
留下的是 `clean-up of old backups FAILED`。主機上沒有人看的時候，備份停了不會有人知道，所以有一個選填的通知：在 `.env` 設 `BUYGO_BACKUP_PING_URL`（見下），或自己看：**每週一次跑 `status.sh`**（〈[每週看一次](#每週看一次statussh)〉）。它讀 `backup.log`：最近一次 `backup ok` 超過 36 小時、
或 14 天內有任何 `FAILED` 就標 ATTENTION。每週而不是每月，是因為備份只留 14 天：備份悄悄停了，每天都有一份好的被刪掉，
隔一個月才看，可能好的備份已經全被刪光。

**備份完成通知（選填）。** 這類服務的帳號要你自己申請：專案不附帳號，腳本也不會替你建立；沒有帳號就不要設。
`.env` 的 `BUYGO_BACKUP_PING_URL` 填 Healthchecks 這類服務給的網址（`https://…`，不能有空白、引號、反斜線、`?`、`#`；
它含一個保密的 token，所以 `.env` 要維持權限 600，腳本與紀錄也不會把它印出來，傳給 `curl` 時走標準輸入，`ps` 看不到）後：
備份全部存好之後 `backup.sh` 請求那個網址一次；備份失敗（不論哪一步）則請求同一個網址加 `/fail`。沒設或留空就和以前完全一樣，不連任何網路。
`curl` 最多等 10 秒、失敗再試兩次；通知送不出去只會印 `backup ping failed (…): the backup itself is not affected`，**不會改變備份的結束碼**，也不會印網址。
網址不合規定（例如 `http://` 的外部網址）時印 `backup ping: BUYGO_BACKUP_PING_URL is not an https:// address …; not pinging`，備份照做。
只有 `http://127.0.0.1…` 與 `http://localhost…` 例外，`test-backup-ping.sh` 的假接收端用它。
通知服務要設成「超過一天（建議 26 小時）沒收到就通知你」，這才是它的用處：`backup.sh` 掛掉、cron 沒跑、主機關機，都不會有失敗的請求，只會少一個請求。
這個設定只有備份腳本讀：`write_env` 不把 `BUYGO_BACKUP_*` 傳進 `api`，所以 `admin check-config`（沒有網路）看不到它。

**每個月再手動對一次備份桶**，因為 `status.sh` 看不到桶，只看得到 `backup.log` 說的話。先看 log：

```bash
tail -n 20 /opt/buygo/deploy/backup.log
```

要看到最近的 `backup ok: buygo-<UTC 時間>.dump`，而且那一天在一兩天以內；再到備份桶（Cloudflare 儀表板 → R2 object storage → 備份桶 → Objects）確認同名的檔案在，
舊的檔案不超過約 15 天。`grep FAILED /opt/buygo/deploy/backup.log` 也要沒有結果。
圖片放在 R2 時不在備份裡；[自己存圖片](#自己存圖片)時會跟著複製到備份桶的 `images/`。

還原會**取代整個資料庫**，備份之後的變動全部回到備份時的樣子。其中兩件和個人資料有關：

- **封存滿 90 天後清掉的收件資料與帳號後五碼**（GB-22）會回來，但 API 啟動時就會再清一次（之後每 24 小時一次；`docs/algorithms.md` A-13 的「session」那一段，`api/cmd/server/main.go` 的清除排程），
  第 3 步啟動 API 之後就不用管。
- **沒寄出的通知信不會補寄**：`restore.sh` 匯入後把它們全部標成不寄（其中有些備份之後已經寄過了）。同一步也把開放中、24 小時內截止或過去 24 小時內已截止的團購與活動記成「這個截止時間已經通知過」，API 起來後不會再發一次「快截止」或「已截止」；代價是其中原本還沒通知的也不會通知。備份之後關掉的通知開關、改過的信箱也回到備份時的樣子。
- **備份之後刪除自己的帳號會回來**（AU-15）：名稱、頭像、Email、登入方式、session（還留著那個 Cookie 的裝置又是登入狀態）、
  訂單與報名上的聯絡方式與收件資料。網站跟使用者說刪除不能復原，隱私權政策說還原後我們會再刪一次，所以**還原之後要由你再刪一次**（AU-20）：
  - 是誰：刪除沒有留紀錄（API 刪除帳號時不寫 log，Caddy 不記請求，API 對資料庫的紀錄只有錯誤與慢查詢）。唯一的線索是**比備份新的那份資料庫**
    裡的 `users.deleted_at`：通常是 `restore.sh` 先存的 `before-restore-<時間>.dump`（第 2a 步把 ID 列出來）；
    還原的不是最新的備份時，備份桶裡更新的備份也有。**主機全毀、還原最新一份備份時，備份之後刪除的帳號沒有辦法知道是誰**（備份每天一份，所以是最後一天內刪除的人），它們會留著。
  - 怎麼刪：第 3 步啟動 API 之後，用主機上的 `admin delete-user`（第 3a 步）。它做的事和使用者自己刪除完全一樣，限制也一樣：
    那個人有沒結束的事、是系統管理員或停權中，它會拒絕並寫出是什麼擋住；處理掉之後再跑一次。沒有強制刪除的選項。
    從 API 啟動到你跑完第 3a 步之間，這些帳號可以登入。
  - 名單本身是個人資料，處理完就刪。

1. 從 Cloudflare 後台下載要用的 `.dump`（或臨時開一把唯讀金鑰，用完就刪），複製到主機。
2. 執行，並照提示輸入 `RESTORE`：

   ```bash
   /opt/buygo/deploy/restore.sh /路徑/buygo-20270101T191500Z.dump
   ```

   它會停掉 API，先把現在的資料存成 `before-restore-<時間>.dump`，再把備份匯入空的資料庫（整份成功或整份不做）。
   匯入失敗時資料庫是空的，用同一個指令把 `before-restore-….dump` 匯回去。

   2a. 把備份之後刪除、現在又回來的帳號的 ID 存成 `deleted-since-backup.txt`。先把 `before-restore-….dump` 匯進一個暫時的資料庫，再和還原後的比對，最後刪掉暫時的資料庫：

   ```bash
   cd /opt/buygo/deploy
   podman exec -i buygo-db sh -c 'createdb -U "$POSTGRES_USER" before_restore && pg_restore -U "$POSTGRES_USER" -d before_restore --exit-on-error' < before-restore-<時間>.dump
   podman exec buygo-db sh -c 'psql -U "$POSTGRES_USER" -d before_restore -Atc "SELECT id FROM users WHERE deleted_at IS NOT NULL" | psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -qAt -c "CREATE TEMP TABLE gone (id uuid)" -c "COPY gone FROM STDIN" -c "SELECT u.id FROM users u JOIN gone USING (id) WHERE u.deleted_at IS NULL"' > deleted-since-backup.txt
   podman exec buygo-db sh -c 'dropdb -U "$POSTGRES_USER" before_restore'
   cat deleted-since-backup.txt
   ```

   一行一個 ID；什麼都沒印表示沒有，第 3a 步就不用做。
3. 照 `Restored.` 開頭那一行的提示執行 `deploy.sh <雜湊>`，它會補上備份之後才有的遷移，並啟動 API。

   3a. 第 2a 步的檔案裡有 ID 時，把那些帳號再刪一次（AU-20）：

   ```bash
   cd /opt/buygo/deploy
   podman exec -i buygo-api admin delete-user < deleted-since-backup.txt
   ```

   每個 ID 回一行：`deleted`、`already deleted`，或 `refused: …`（寫出是什麼擋住，例如還沒取貨的訂單所在的團購 ID、是系統管理員、停權中）。
   有被拒絕的，先把擋住的事處理掉（請團主結束那張訂單、改掉角色、解除停權），再跑同一個指令；已經刪掉的會回 `already deleted`，重跑是安全的。
   只要有一個沒刪掉，指令最後會多一行 `admin failed … users were not deleted`，結束狀態不是 0。
   全部都是 `deleted` 或 `already deleted` 之後，`rm deleted-since-backup.txt`。

   3b. 自己存圖片時先跑 `restore-images.sh`。然後（兩種都要）跑一次，看報告的 `restored:`（〈[還原資料庫之後](#還原資料庫之後)〉）：

   ```bash
   /opt/buygo/deploy/prune-images.sh --apply
   ```

   還原的是較舊的備份時，接著跑 `podman exec buygo-api admin make-previews --apply`（〈[補做連結預覽的圖](#補做連結預覽的圖)〉）。
4. 確認網站的資料正確後，刪掉主機上的兩個 `.dump`（裡面有個人資料）。

#### 還原資料庫之後

還原回來的資料可能用到已經在 `trash/` 的圖片，之後的備份也可能引用很久以前就移入的檔案。

**還原資料庫只用 `restore.sh`**。自己用 `pg_restore`、或用主機的快照／映像檔還原過，要在 API 啟動之前寫下暫停（`deploy`），再照下面的順序做：

```bash
echo "pending $(date -u +%Y-%m-%dT%H:%M:%SZ)" > /opt/buygo/deploy/prune-hold
```

順序是：

1. `restore.sh`。它寫下 `prune-hold`（暫停）。
2. `deploy.sh`。
3. 自己存圖片時才做：`restore-images.sh`。
4. `prune-images.sh --apply`，看報告的 `restored:` 搬回了幾張。

**暫停**的意思：第一次成功（結束狀態 0）的 `--apply` 把時間記在 `prune-hold`；之後要有比它晚超過 15 天的成功備份，才會再刪 `trash/` 裡的東西。在那之前照樣可以跑，搬移與搬回不受影響。
還沒有成功的 `--apply` 時，`status.sh` 的 `pictures clean-up` 是 ATTENTION。主機的時間比還原那一刻早時，這次不記下時間，要先把時間校正。`prune-hold` 讀不懂（不是上面那一行的格式）時也不記下時間：照上面的指令重寫一次，再跑 `--apply`。`prune-hold` 不要自己刪或改。
自己存圖片時，`restore-images.sh` 會把備份裡的每一張圖片都放回原處，包括早就沒人用的。複製進來 48 小時內的不會被搬，但算在原處圖片的總數裡。
所以放進空的儲存（換主機）後馬上 `--apply`，看到的都是新圖片：結束狀態 0，暫停記下這次的時間。兩天後沒人用的那些才算可搬，超過 20% 就停下（結束狀態不是 0），
已記下的時間照樣有效（那次執行已經把還原後資料用到的圖片都放回來了）。儲存裡原本就有舊圖片時，可能第一次就停下，這時沒有記下時間。停下時看過報告後加 `--max-move` 再跑。

#### 主機以外要留一份的東西

有些東西只在主機上，既不在資料庫的備份裡，也不在儲存庫。主機全毀時它們跟著不見，所以要放在**自己的密碼管理工具**（不是儲存庫、不是聊天）。
清單第 6 節有一步確認你做了。丟了的後果與補法（程式與腳本逐項查過）：

| 東西 | 在哪裡 | 丟了會怎樣、怎麼補 |
|---|---|---|
| 備份桶的金鑰（`BUYGO_BACKUP_S3_*`） | 主機的 `.env`；建立時 Cloudflare 只顯示一次 | 沒有它也拿得到備份：用 Cloudflare 帳號登入儀表板下載。不能再備份、備份桶的金鑰要重建（R2 → Manage API tokens 建一把新的，舊的刪掉，填進新主機的 `.env`）。**Cloudflare 帳號本身**要在密碼管理工具裡，那是備份的入口 |
| 圖片桶的金鑰與 R2 端點（`BUYGO_S3_*`） | 主機的 `.env`；同上 | 在儀表板建一把新的、填進 `.env`、重新部署；圖片在桶裡，不受影響。丟了之前這段時間無法上傳圖片 |
| 三家登入的 ID 與密鑰（`BUYGO_DISCORD_CLIENT_*` 等） | 主機的 `.env`；各家後台 | ID 與回呼網址在各家後台看得到；密鑰丟了就在後台重新產生（各家畫面的位置以畫面為準，這裡沒有逐家查證）。補好之前那一家登入不能用 |
| `BUYGO_COOKIE_KEY` | 主機的 `.env` | **只簽登入過程中的 10 分鐘 cookie**（`docs/algorithms.md` A-13、`api/cmd/server/main.go` 的警告）；登入狀態在資料庫，所以換新的金鑰**不會**讓任何人登出，只會讓換金鑰那一刻正在登入的人失敗、重來一次。丟了就 `openssl rand -base64 32` 產生新的，不必留 |
| `DB_PASSWORD` | 主機的 `.env`（與 `env/db.env`） | 不必留。它只在**第一次建立資料庫**時生效，備份不含它；新主機用新的隨機值，還原照常成功（演練每次都是這樣）。主機還在、只有 `.env` 不見時，`/opt/buygo/deploy/env/db.env` 與 `env/api.env` 裡有一份。`DB_USER`、`DB_NAME` 用範本的值，不要改（備份裡的資料表屬於那個使用者；改了會不會還原失敗沒有試過） |
| 部署金鑰（`~/buygo-deploy`，私鑰） | 你的電腦、GitHub 的 `DEPLOY_SSH_KEY`（GitHub 不會再顯示） | 公鑰那一行只在主機的 `~deploy/.ssh/authorized_keys`。私鑰留著：`ssh-keygen -y -f ~/buygo-deploy` 可重做那一行。私鑰也丟了就照清單第 4 節產生新的一對，換掉主機上那一行與 GitHub 的 secret；只是麻煩，沒有損失 |
| `/opt/buygo/sites/` 裡的 `*.caddy`（目前沒有） | 只在主機 | 沒有地方可以還原，要自己重寫。放了網站就把檔案留一份 |
| Caddy 的憑證與 ACME 帳號（volume `buygo-caddy-data`） | 只在主機 | 不必留。新主機的 DNS 指過去之後 Caddy 自己重新申請。Let's Encrypt 對**同一組網域**每 7 天最多發 5 張，換新的 ACME 帳號也不能避開（[官方說明](https://letsencrypt.org/docs/rate-limits/)，2026-12-18 讀到的數字）：一次重建沒問題，**不要為了試而反覆重建同一個網域** |
| `deployed.log`（哪一版在跑） | 只在主機 | 不必留。新主機清單第 8 節部署時會建立新的。找「舊主機最後跑的版本」：GitHub → Actions → Deploy，最近一次成功的執行，它的 tag 就是；沒有的話用 `main` 最新、`Images` 成功的那個提交（遷移只往後加，比備份新的版本會補上遷移） |
| crontab、`/etc/buygo/cloudflare-ips.txt`、防火牆、swap | 只在主機 | 都在清單第 4、9 節重做，不必留 |

#### 換主機或主機全毀時

只靠備份桶（Cloudflare 帳號）、儲存庫與上表留下來的東西。舊主機不必還在，也不需要舊主機上的任何檔案。
2026-12-18 的演練（`deploy/rehearsal/second-host.sh`）照這些步驟做過一遍，見下面「沒演練的」。

1. 準備好上表的東西，和 Cloudflare 與 GitHub 的登入。**舊主機掛了、網站已經不通，DNS 可以先改**，所以第 2 步就把 Cloudflare 的 A 記錄改指新主機（Caddy 要靠它申請憑證）。
2. 新主機做 [launch-checklist.md](launch-checklist.md) 第 4 節（含部署金鑰：用留著的那一對，或產生新的）。
3. 第 6 節：`.env` 從範本開始，`DB_PASSWORD` 用新的隨機值，其餘用密碼管理工具裡的值；`BUYGO_COOKIE_KEY` 新舊都可以。`/opt/buygo/sites/` 的檔案放回去。
4. 第 7 節：GitHub 的三個 secret 換成新主機的（IP、known hosts；部署金鑰換了的話也換它）。
5. 第 8 節：**先部署一個版本**（版本的找法見上表 `deployed.log` 那一行）。這會建好單元檔與空的資料庫，下一步的還原需要它們。
   部署完照清單第 8 節手動跑一次 Cloudflare 位址的工作（管理者）：`sudo systemctl start buygo-cloudflare-ips.service`。沒跑過時 `cloudflare-ips.log` 是空的，`status.sh` 的 `Cloudflare addresses` 是 ATTENTION；不經過 Cloudflare（`direct`）也一樣要跑，它記 `skipped`，算 OK。
6. 取得備份：Cloudflare 儀表板 → R2 object storage → 備份桶 → Objects，下載最新的 `buygo-<UTC 時間>.dump`（名字裡的時間就是備份的時間：那之後的資料救不回來）。
   儀表板下載不了時，臨時建一把唯讀金鑰，用完就刪。再放到新主機，屬於 `deploy`：

   ```bash
   scp buygo-<時間>.dump <管理者>@<主機 IP>:                                                                  # 你的電腦
   sudo install -m 600 -o deploy -g deploy ~/buygo-<時間>.dump /home/deploy/ && rm ~/buygo-<時間>.dump         # 主機（管理者）
   ```

7. 還原：（deploy）`/opt/buygo/deploy/restore.sh /home/deploy/buygo-<時間>.dump`，輸入 `RESTORE`。它會停掉 API，存下現在（空的）資料庫，再匯入。
8. 照它印出的 `Restored.` 開頭那一行的提示執行 `deploy.sh <雜湊>`（雜湊是第 5 步部署的那一版）。
9. 自己存圖片的話先跑 `/opt/buygo/deploy/restore-images.sh`（〈[自己存圖片](#自己存圖片)〉）。然後（兩種都要）`/opt/buygo/deploy/prune-images.sh --apply`
   （〈[還原資料庫之後](#還原資料庫之後)〉）。在它成功之前，`status.sh` 的 `pictures clean-up` 是 ATTENTION，下一步不會出現 `all ok`。然後 `podman exec buygo-api admin make-previews --apply`（〈[補做連結預覽的圖](#補做連結預覽的圖)〉）。
10. 備份：設好 crontab（清單第 9 節）並手動跑一次 `/opt/buygo/deploy/backup.sh >> /opt/buygo/deploy/backup.log 2>&1`，讓桶裡有新主機自己的備份。
    跑 `/opt/buygo/deploy/status.sh`：**在這次備份之前**，`last backup` 是 ATTENTION（新主機的 `backup.log` 是空的），圖片放 R2 時 `pictures stored` 也是（新主機還沒拉過 aws-cli 映像，第一次備份才拉），其他項目是 OK；跑完備份後最後一行是 `all ok`。
11. 刪掉主機上的 `.dump`（有個人資料）。
12. **備份之後刪除自己帳號的人會回來，而這時沒有辦法知道是誰**：舊主機不在了，沒有比備份新的資料庫可以比對（上面的 2a、3a 兩步做不了；新主機現在的 `before-restore-….dump` 是空的資料庫）。
    他們的帳號留著，只能等他們自己再聯絡你。舊主機還活著的搬家（不是全毀）就不同：先在舊主機跑 `backup.sh`、停掉它的 API（`systemctl --user stop buygo-api`），
    搬完之後照上面的 2a、3a 用舊主機的資料庫列出名單。

**演練沒做的**：真的 DNS 與真的憑證（演練的 Caddy 用自己的憑證）、Cloudflare 儀表板的下載（演練從替代 R2 的容器用金鑰取檔）、
密碼管理工具與金鑰重建、第 4 步換 GitHub 的三個 secret、第 3 步把舊主機 `/opt/buygo/sites/*.caddy` 放回去（新主機上的 `other.caddy` 是 `up.sh` 自己建的）、
自己存圖片時的 `restore-images.sh`（演練只做 R2 的做法）、備份之後刪帳號的那一步、
第 10 步的 cron 真的在時間到時跑起來（演練把那一行用標準輸入放進 `crontab`、讀回來確認，不等排程時間；`crontab -e` 的編輯器也沒用）。

### 清掉沒人用的圖片

API 容器裡的 `admin prune-images` 找出沒有任何資料引用的圖片（規則：UP-05～07、`docs/algorithms.md` A-16c）。主機上用 `prune-images.sh` 跑它（`deploy`），
沒有排程：`status.sh` 的 `pictures stored` 長大了、或你想清的時候手動跑。它分三步：

1. **搬到 `trash/`**：沒被引用、而且存了滿 48 小時的圖片。
2. **被引用就搬回**：`trash/` 裡又有資料用到的圖片，搬回原處。
3. **真的刪掉**：`trash/` 裡滿 30 天、仍沒被引用、而且最後一次成功的備份比它移入的時間晚超過 15 天的。**刪掉的救不回來**，R2 上也一樣。

先只看報告（什麼都不改）：

```bash
/opt/buygo/deploy/prune-images.sh
```

報告裡 `to restore`、`to move`、`to expire` 是加了 `--apply` 會做的數量，下面列出前幾個檔名。看起來合理再跑：

```bash
/opt/buygo/deploy/prune-images.sh --apply
```

- **`preview copies:` 那一行**：封面給連結預覽用的 JPEG 副本（`.jpg`，PV-08、PV-09）跟著原圖走，數目另列：`live`、`trash` 是原處與 `trash/` 裡的張數，
  `restored`、`moved`、`expired` 是這次搬回、移入、刪掉的（沒加 `--apply` 時是會做的）。其他行的張數都只數原圖。`failed:` 列的檔名可能是 `.jpg`。
- **一直失敗的副本要處理掉**：任何一個檔案（副本也算）處理失敗，那次執行就以非 0 結束。每次都失敗的話，還原資料庫之後的暫停不會解除，`trash/` 裡什麼都不刪，
  直到問題解決（寧可不刪）。
- **能不能刪由腳本決定**：它從 `backup.log` 最後一個 `backup ok` 的備份名稱取時間，當作指令的 `--last-backup` 傳進去。要傳，那一行之後一定要有
  `clean-up of old backups ok`（清舊備份做完了）、沒有 `FAILED`，而且沒有還原之後的暫停（上面）。通過之後腳本再列一次備份桶本身：要列得成功、那個備份檔在桶裡、
  沒有比它早超過 14 天的備份檔、也沒有時間在未來的。任何一項不成立（包括列不出來、設定缺少）就不傳，印一行原因，也記在 `prune.log`：搬移與搬回照做，只是這次不刪。
  這個版本之前寫的 `backup.log` 沒有 `ok` 那一行，要等下一次成功的備份之後才會刪。
- **絕對不要自己拿 `admin prune-images` 加 `--last-backup` 跑**：時間給錯，保留中的備份檔引用的圖片就永遠不見了。腳本也不收這個參數。
- **超過 20% 就停**：要搬的超過原處圖片的 20% 時，一張都不搬、也不刪（搬回照做），`--apply` 以非 0 結束。通常代表資料庫不對或少了資料。先跑一次不加 `--apply` 的，
  看完清單、知道原因，再手動用 `--max-move N`，一次只搬最舊的 N 張：`prune-images.sh --apply --max-move 100`。
- **資料庫沒有引用任何圖片時拒絕執行**（例如還沒有人上傳過圖片的新網站），結束狀態不是 0，`status.sh` 會標 ATTENTION，直到下一次成功的執行。
- **`trash/` 不是私密的**：用 R2 時，搬進 `trash/` 的圖片在刪掉之前（至少 30 天）仍可從公開網址 `…/trash/<原來的檔名>` 讀到。自己存圖片時網站不轉送 `trash/`。
- **手動另外留的備份不受保護**：下載到自己電腦的 `.dump`、主機上放超過 15 天的 `before-restore-*.dump`，它們引用的圖片可能已經刪掉。這裡只算備份桶裡 14 天內的自動備份。
- **同時只做一件**：和 `backup.sh`、`restore.sh`、`restore-images.sh` 共用一個鎖（`.ops.lock`）。清圖片時另外幾個會等（最多一小時）；反過來它直接拒絕，等一下再跑。
- **`backup.log` 不要改、也不要從別台主機複製**；換了備份桶，舊桶裡的備份檔不受保護。
- **搬家之後，舊主機不要再跑 `prune-images.sh`**：它看的是自己那份舊的資料庫，會把新主機的圖片當成沒人用而搬走、之後刪掉。
- 每次執行在 `prune.log` 記一行（時間、`report` 或 `apply`、結束狀態、報告的最後一行，沒刪時加上原因）；`status.sh` 看最後一行。
- **沒有驗證過**：真的 R2（只在 SeaweedFS 上測過；`Content-MD5`、覆寫時修改時間是否更新都沒有查證）。

### 補做連結預覽的圖

貼團購或活動的連結時，聊天服務顯示的圖是封面的 JPEG 副本（PV-07、PV-10、`docs/algorithms.md` A-16d）。上傳封面時會自己做；
`admin make-previews` 替沒有副本的封面補做。什麼時候跑：

- 這個功能第一次部署之後，跑一次（之前上傳的封面沒有副本）。
- 還原**較舊的**備份之後：先 `prune-images.sh --apply`（把 `trash/` 裡用得到的圖片搬回），再跑這個。
- 換了圖片儲存服務之後。

```bash
podman exec buygo-api admin make-previews            # 只看
podman exec buygo-api admin make-previews --apply    # 做
```

網站開著就可以跑。它在 `buygo-api` 容器裡是另一個行程，和 API 共用那個容器的記憶體上限（〈[記憶體](#記憶體)〉），挑沒什麼人上傳的時候跑。
它和清圖片用同一把鎖：一個在跑時另一個拒絕執行。這時跑 `prune-images.sh` 會以非 0 結束，`status.sh` 的 `pictures clean-up` 是 ATTENTION，直到下一次成功的執行。
報告最後列最多 20 個鍵；`missing` 是資料用到、但桶裡沒有原圖的封面，`failed` 是做不出來或存不進去的，看過原因後可以再跑一次。

### Cloudflare 的位址

經過 Cloudflare 的代理時，主機用 Cloudflare 公布的位址範圍做兩件事：防火牆只讓它們連 80 與 443（`firewall.sh cloudflare`），
Caddy 只相信它們說的訪客位址（`deploy.sh` 把清單寫進 `buygo-web` 的 `CLOUDFLARE_IPS`）。兩邊讀**同一份清單** `/etc/buygo/cloudflare-ips.txt`，
屬於 root，`deploy` 讀得到、改不了。Cloudflare 的範圍很少變，而且新的範圍會先加進清單、之後才開始使用
（[Cloudflare 的說明](https://developers.cloudflare.com/fundamentals/concepts/cloudflare-ip-addresses/)）；兩邊不一致時，
防火牆擋掉新範圍會讓部分訪客看到 522，Caddy 不相信新範圍會讓流量限制器把整個 Cloudflare 節點當成同一位訪客。

**每週更新**：`buygo-cloudflare-ips.timer`（系統層級，root）每週二台灣時間 04:00 起的一小時內執行 `cloudflare-ips-update.sh`，主機關著錯過時開機後補跑。它：

1. 防火牆不是 `cloudflare` 模式（有沒有 `cloudflare-ipv4` 這個 ipset）就什麼都不做，記 `skipped`。所以不經過 Cloudflare 的主機也可以裝著。
2. 用 HTTPS 抓三份：文字清單 `https://www.cloudflare.com/ips-v4`、`https://www.cloudflare.com/ips-v6`，與 API 的
   `GET https://api.cloudflare.com/client/v4/ips`（[說明](https://developers.cloudflare.com/api/resources/ips/methods/list/)；
   2026-12-18 從演練的主機與開發機不帶 token 都回 200，所以不用 token）。檢查憑證、只用 TLS 1.2 以上、不跟轉址、每份最多 64 KiB 與 30 秒、
   只收 200；任何一份不對就整次放棄。Cloudflare 沒有公布簽章或檢查碼，**HTTPS 的憑證是唯一的來源證明**；兩個不同的主機名稱必須給出同一組範圍。
   API 哪天開始要 token，這個工作就會一直 `failed`，要改程式。
3. 動手之前檢查（`cloudflare-ips-check.py`，數字的理由寫在檔案開頭）：每一行都是 `位址/前綴` 的 IPv4 或 IPv6 網段；沒有私有、共用、
   loopback、link-local、群播、保留的範圍，IPv6 必須在 `2000::/3` 裡；沒有 `/0`，IPv4 不寬於 `/12`、IPv6 不寬於 `/24`（今天最寬是 `/13` 與 `/29`）；
   兩種都有、各不超過 50 筆、沒有重複。和使用中的清單比，一次最多加 5 筆、最多刪掉五分之一（今天 22 筆，就是 4 筆）。
   不合格的清單記 `refused` 與原因，什麼都不動。
4. 和使用中的一樣就記 `unchanged`；不一樣時先換防火牆（失敗就把舊的放回去，記 `failed`），再換 `/etc/buygo/cloudflare-ips.txt`，
   再換 Caddy：以 `deploy` 的身分執行寫死在腳本裡的指令，先用 `caddy validate` 確認 Caddy 接受，改 `env/web.env` 的那一行，重啟 `buygo-web`
   （網站中斷幾秒，所以只在清單變了的時候，而且在半夜）。有經由 Actions 的部署正在跑時等它跑完（在主機上手動跑的 `deploy.sh` 不拿這個鎖）。記 `changed: added …; removed …`。
5. 每次都把防火牆（執行中與永久的設定）與執行中的 Caddy 和清單比一次，不一樣就補上。所以換到一半失敗時（例如防火牆換好了、Caddy 沒有：
   新範圍進得來，但 Caddy 還不相信它們說的訪客位址），下一次會補完；記 `failed` 時那一行會寫出現在是什麼狀態。

**哪一份清單算數**：主機上的 `/etc/buygo/cloudflare-ips.txt`。repo 與映像裡的 `cloudflare-ips.txt` 只是新主機的起始版本（清單第 4 節放上去）；
`deploy.sh` 只在主機沒有那一份時才用映像裡的，所以部署不會把比較舊的清單放回去。

**誰能做什麼**：這個工作以 root 執行，所以它執行或讀取的東西都屬於 root（`/usr/local/lib/buygo/`、`/etc/buygo/`，有別人能寫的檔案它就不跑，記 `failed`）。
它不執行 `/opt/buygo/deploy/` 的任何腳本，也不寫那裡的檔案：Caddy 那一段與紀錄檔都以 `deploy` 的身分做。`deploy`（以及部署進來的腳本）
可以讓它以為 Caddy 已經是新清單，或讓它多重啟幾次 `buygo-web`，這些 `deploy` 本來就做得到；它改不了清單、防火牆、腳本或排程。

**控制了來源的人**（假冒 Cloudflare 的憑證，或 Cloudflare 本身出錯）：一次最多加 5 個公開的範圍（每個不寬於 `/12`），讓那些位址也能連到 80／443，
並讓 Caddy 相信它們說的訪客位址（可以假冒流量限制器看到的位址）；一次最多刪掉五分之一的範圍（部分訪客 522）。每週重複可以慢慢換掉整份清單，
每一步都會記在紀錄裡。要兩個主機名稱的回答一致，所以只騙到其中一個不夠。

**看紀錄**（管理者）：每次一行，`unchanged`、`changed`、`skipped`、`refused` 或 `failed`。沒有另外的通知，**失敗只看得到紀錄**：`status.sh` 每週看它的最後一行（`failed`、`refused`，或超過 9 天沒有新的一行都標 ATTENTION）。原因看 journal：

```bash
journalctl -t buygo-cloudflare-ips -n 10 --no-pager
```

```bash
systemctl list-timers buygo-cloudflare-ips.timer
```

`/opt/buygo/deploy/cloudflare-ips.log`（`backup.log` 旁邊）有同樣的行，但那是 `deploy` 的檔案；以 journal 為準。想馬上跑一次：
`sudo systemctl start buygo-cloudflare-ips.service`，再看上面的紀錄。

**`refused` 的時候**：先看原因。確定新的清單是對的（例如 Cloudflare 一次加了很多範圍），自己核對後放上去，再跑一次（它會讓防火牆與 Caddy 跟上）：

```bash
sudo install -m 644 ~/新的清單.txt /etc/buygo/cloudflare-ips.txt
sudo systemctl start buygo-cloudflare-ips.service
```

**更新這些檔案**：屬於 root 的檔案不會隨部署更新。`firewall.sh`、`cloudflare-ips-update.sh`、`cloudflare-ips-check.py` 或 `systemd/` 改了時，
管理者照清單第 4 節再放一次（從那個版本的原始碼）：

```bash
scp deploy/firewall.sh deploy/cloudflare-ips-update.sh deploy/cloudflare-ips-check.py deploy/systemd/buygo-cloudflare-ips.* <管理者>@<主機 IP>:   # 你的電腦，在 repo 根目錄
sudo install -m 755 -o root -g root ~/firewall.sh ~/cloudflare-ips-update.sh ~/cloudflare-ips-check.py /usr/local/lib/buygo/                  # 主機（管理者）
sudo install -m 644 -o root -g root ~/buygo-cloudflare-ips.service ~/buygo-cloudflare-ips.timer /etc/systemd/system/ && sudo systemctl daemon-reload
```

訪客不在台灣時，把 `systemd/buygo-cloudflare-ips.timer` 的 `Asia/Taipei` 換成訪客的時區再放一次。

### 不經過 Cloudflare

網域不在 Cloudflare、架測試機、或不想用它的時候，訪客可以直接連到主機。程式、Caddy 與部署腳本都不用改，`.env` 也沒有要切換的設定；
照 [launch-checklist.md](launch-checklist.md) 做，只換掉這幾項：

| 清單裡的項目 | 改成 |
|---|---|
| 第 1 節：把網域加進 Cloudflare、改 nameserver | 跳過，DNS 留在原本的地方 |
| 第 3 節：R2 的圖片桶接自訂網域 | 自訂網域要求網域在同一個 Cloudflare 帳號。不在的話改用別家 S3 相容的儲存服務（要能公開讀取），端點填 `BUYGO_S3_ENDPOINT`，區域填 `BUYGO_S3_REGION`，第 6 節的 `BUYGO_IMAGE_PUBLIC_BASE_URL` 填那家給的公開讀取網址（要 https）。只在本機的 SeaweedFS 上測過，別家沒有測過 |
| 第 4 節：設定防火牆 | 最後一個指令改成 `sudo /usr/local/lib/buygo/firewall.sh direct`：80 與 443 對所有人開放，`rich rules` 一樣是四條，但沒有 `source`。其他照做：每週的工作看到防火牆不是 `cloudflare` 就什麼都不做，記一行 `skipped` |
| 第 4 節：Cloudflare 的加密模式與各項功能 | 跳過 |
| 第 4 節：新增 A 記錄 | 在你的 DNS 服務新增，直接指到主機的 IP；`dig +short <網域>` 要回傳主機的 IP。DNS 在 Cloudflare 的話選「僅 DNS」 |
| 第 8 節：確認憑證 | 不會有 `cf-ray` 這一行；憑證還沒好時是連線錯誤，不是 525／526 |
| 第 8 節：確認繞過 Cloudflare 連不到主機 | 80 與 443 會開著；8080、8443、5432 仍然不能開 |
| 第 9 節：上線檢查 | 不加 `SITE_PROXY=cloudflare`；最後一行少一項（三家登入都開時是 `9 passed`） |

**隱私權政策要跟著改**：`/privacy` 寫的是經過 Cloudflare 的代理（建議的做法）。不經過它時，連線不再由 Cloudflare 代理，要改那幾句
（`web/src/app/features/legal/privacy-page.component.html`）；清單開頭的「依實際部署核對隱私權政策」逐項列出要對照的東西。

少了什麼：主機的位址是公開的，沒有人幫忙擋攻擊流量，靜態檔也沒有 CDN。兩種做法之後可以互換：DNS 改好後用另一個字再跑一次
`sudo /usr/local/lib/buygo/firewall.sh`，每週的工作會跟著換。

**測試機**用同一套做法，但要有自己的網域、儲存桶與金鑰，不要和正式環境共用。登入只申請一、兩家也可以：另外幾家的 `.env` 留空就不啟用，
上線檢查加上 `LOGINS=google` 這樣的清單；清單第 6 節檢查空值的那個指令只印出留空的那幾個，第 9 節的 `/auth/providers` 只列出有啟用的。只想用假登入試功能的話，用本機的 compose 就好；正式的腳本不允許假登入，
而 compose 那一組不可以開到公開網路：任何人都能用假登入變成系統管理員。

### 自己存圖片

不想用 R2 存圖片時，可以在同一台主機多跑一個容器 `buygo-storage`（SeaweedFS）。它只在 pod 裡面開，從外面連不到；
訪客從 `https://<網域>/images/…` 讀圖片，由 Caddy 去拿，所以不需要另一個網域。和經不經過 Cloudflare 無關，兩種都可以搭配。

照 [launch-checklist.md](launch-checklist.md) 做，換掉這幾項：

| 清單裡的項目 | 改成 |
|---|---|
| 第 3 節：圖片桶、它的自訂網域與金鑰 | 跳過 |
| 第 3 節：備份桶 | **仍然需要，而且要在別台機器上**：R2，或別家 S3 相容的服務。圖片也會備份到這裡 |
| 第 3 節：備份桶不要加刪除的規則 | 同樣不用設。`backup.sh` 只刪 `buygo-<時間>.dump` 這種名字的舊備份，`images/` 底下的圖片備份不會動；桶若有規則，圖片的備份也可能被刪掉 |
| 第 6 節：`BUYGO_S3_ENDPOINT` | 照字面填 `http://storage:8333`；`deploy.sh` 看到這個值就會裝上儲存容器 |
| 第 6 節：`BUYGO_S3_BUCKET` | `buygo-images` 就好，`deploy.sh` 會建立 |
| 第 6 節：`BUYGO_S3_ACCESS_KEY_ID`、`BUYGO_S3_SECRET_ACCESS_KEY` | 自己產生，各跑一次 `openssl rand -hex 24` |
| 第 6 節：`BUYGO_IMAGE_PUBLIC_BASE_URL` | `https://<網域>/images`（不是這個值 `deploy.sh` 會停下來） |
| 第 6 節：多加一行 `BUYGO_BACKUP_S3_ENDPOINT` | 備份桶的端點；R2 是 `https://<帳號 ID>.r2.cloudflarestorage.com`。別家需要指定區域時再加 `BUYGO_BACKUP_S3_REGION` |

要自己負責的事：

- **備份**：`backup.sh` 匯出資料庫之後，會把備份桶裡還沒有的圖片複製到 `images/` 底下。沒設 `BUYGO_BACKUP_S3_ENDPOINT`，
  或位址是 `//storage:`、`//localhost`、`//127.` 這幾種時，腳本會停下來（主機自己的 IP 或網域它認不出來，要自己確認備份桶在別台機器上）：硬碟壞掉時備份會一起不見。最近一次備份之後上傳的圖片，主機全毀時救不回來。
- **磁碟**：每張圖通常是幾百 KB 以內；映像本身約 800 MB。可用空間低於 10% 時儲存服務不再收新圖，留空間給資料庫，上傳會失敗，看圖不受影響。偶爾用 `df -h` 看一下。
- **圖片不會自己清掉**：和 R2 一樣，換掉或刪掉的圖片要手動清（〈[清掉沒人用的圖片](#清掉沒人用的圖片)〉）。`status.sh` 的 `pictures stored` 這一項列的是主機上的儲存容器，
  數字與門檻（5 GB、20,000 個物件）都和 R2 的一樣；這裡沒有 R2 的免費額度，限制是這台主機的硬碟（`disk` 兩項，80% 就 ATTENTION），到了怎麼辦見〈[每週看一次](#每週看一次statussh)〉。
- **記憶體**：2026-12-18 在演練量到閒置約 105 MiB、收圖時約 130 MiB；單元檔給它 256 MiB 的上限（〈[記憶體](#記憶體)〉）。
- **隱私權政策**：`/privacy` 寫的是圖片與資料庫備份放在 Cloudflare，並列出 Discord、LINE、Google 三種登入；自己存圖片、備份放在別家、或只開其中幾種登入時，
  要改那幾句（`web/src/app/features/legal/privacy-page.component.html`）。換了做法的網站都要自己改這一頁，程式不會替你改。

換主機或主機全毀時，照〈[備份與還原](#備份與還原)〉做，部署完再把圖片複製回來（`trash/` 不備份、也不複製回來），已經在的不會動，中斷了可以再跑一次：

```bash
/opt/buygo/deploy/restore-images.sh
```

已經有圖片的網站要在 R2 與自己存之間換，**換設定之前要先自己把全部物件複製到新的地方**（物件鍵不變，資料庫不用改），沒有附腳本。
從自己存換回 R2 時，`deploy.sh` 會移除儲存容器，圖片仍留在 volume `buygo-storage-data`。

### API 開多份

程式可以同時跑多份，接同一個資料庫：登入狀態、權限、訂單與名額都以資料庫為準，不需要把同一個人固定到同一份。
這裡的單元檔與 `deploy.sh` 只跑一份；要開多份得自己安排（例如多台主機或 Kubernetes），並注意：

- **設定要一樣**，尤其是 `BUYGO_COOKIE_KEY`：登入從一份開始、在另一份完成時要用它驗證。
- **遷移先跑一次**（`migrate up`），再換上新版；伺服器自己不會跑遷移。
- **兩個上限會變鬆**：每日上傳次數（每人 100 次）與流量限制（每個位址預設每秒 100 次，`RATE_LIMIT_RPS`、`RATE_LIMIT_BURST`）記在各自的記憶體裡，
  開 N 份時最多變成 N 倍，重新啟動就歸零。要嚴格共用時，照 `api/internal/adapter/memory` 的方法用資料庫或 Redis 寫一份，在 `api/cmd/server/main.go` 換掉。
- **每人同時上傳 2 個的上限**（UP-04）也記在各自的記憶體裡，開 N 份時每人最多同時 2N 個。
- **頻道試發的間隔**（NT-32，每個團購或活動 10 秒一次）也記在各自的記憶體裡。
- **每天的清除工作**（過期的登入與邀請、封存 90 天的個人資料）每份都會跑，同時跑也沒關係。
- **前面的代理**要把請求分給每一份（Caddy 是在 `site.conf` 的 `reverse_proxy` 列出全部），而且仍然只能有一層把訪客位址放進 `X-Forwarded-For`。
- **資料庫的連線數**要夠所有份一起用：`max_connections` 是 40，每份 API 最多用 20 個（〈[記憶體](#記憶體)〉）。

2026-12-17 在本機開兩份、由 Caddy 輪流分配，端對端流程全部通過。

### 同一個 Caddy 上的其他網站

主機上要再跑別的小服務、用不同的網域分開時，不必再裝一個反向代理：`buygo-web` 裡的 Caddy 也會讀主機的 `/opt/buygo/sites/` 裡每一個
`*.caddy` 檔（單元檔把它唯讀掛在容器的 `/etc/caddy/sites/`，`Caddyfile.prod` 最後一行 `import` 它們）。目前沒有放任何網站，只有這個擴充點。

- **誰能放**：`deploy`，也就是管理者 `sudo -iu deploy` 之後（和改 `.env` 一樣）。理由：Caddy 本來就以 `deploy` 的身分跑，額外的網站能做的事
  `deploy` 本來都做得到；改成屬於 root 也擋不住 `deploy`（`/opt/buygo` 是它的，可以把資料夾換掉），還會讓 Podman 不能替 SELinux 標記它（單元檔的 `z`）。
  GitHub 的部署金鑰不能寫檔案（〈[部署金鑰能做什麼](#部署金鑰能做什麼)〉）。
- **部署不會動它**：`deploy.sh` 只在資料夾不存在時建立它，放一個只有註解的 `README.caddy`（資料夾裡一個 `*.caddy` 都沒有時，Caddy 每次啟動會記一行
  `No files matching import glob pattern` 的警告，網站照常；2026-12-18 在 Caddy 2.11.9 上確認）。不要刪掉資料夾：`buygo-web` 少了它會啟動不了，下一次部署才會再建。
- **全域設定也適用於它們**：`Caddyfile.prod` 開頭的設定（只相信 Cloudflare 說的訪客位址、只開 HTTP/1.1 與 HTTP/2、憑證從 80 埠驗證）對額外的網站一樣有效。
  檔案裡**不能**有自己的全域設定區塊（沒有網址的 `{ … }`），Caddy 會拒絕；片段名稱 `site`、`api`、`page_headers`、`page_request`、`preview_page`、`log_server_errors` 已經用掉。也**不要**寫 BuyGo 自己的網域或 `:443`
  這類全部接收的網址：Caddy 接受它們（不會報錯），可能搶走 BuyGo 的請求。

**它怎麼連到服務**（2026-12-18 在演練的 AlmaLinux 10、Podman 6.1、`pasta` 上試過）：從 pod 裡面用 `host.containers.internal`（`169.254.1.2`）。
連得到主機上監聽所有位址（`0.0.0.0`）的服務，以及 `deploy` 另外跑、用 `-p 9004:80` 發布的容器；**連不到**只監聽 `127.0.0.1` 的服務或
`-p 127.0.0.1:…` 發布的容器；從 pod 裡連主機自己的 IP 會連回 pod 自己。那些埠從外面仍然連不到：防火牆只開 SSH 與轉到 Caddy 的 80／443
（演練從外面連得到的是 `Host is unreachable`），所以**不要**在防火牆替它們開埠。範例：網域 `other.example.com`，服務在主機的 3000 埠：

```
# Another domain, to a service on this host that listens on port 3000.
other.example.com {
	reverse_proxy host.containers.internal:3000
	handle_errors {
		import log_server_errors
	}
}
```

（演練每次都放一份一樣的檔案，網域是 `other.localhost`、埠是 9090。）

**要讓它的 5xx 留在紀錄裡**：BuyGo 的網站有自己的 `handle_errors`，同一個 Caddy 上別的網站因此只用 DEBUG 記錄 5xx（例如服務沒開時的 502），
`journalctl` 裡看不到。上面的範例裡有這幾行；每個網站的區塊都要加：

```
	handle_errors {
		import log_server_errors
	}
```

**主機外面要做的**：那個網域的 DNS 指到主機。防火牆是 `cloudflare` 模式時只有 Cloudflare 連得進來，所以它也要在 Cloudflare 而且「已代理」，
加密模式同樣是「完全（嚴格）」、Always Use HTTPS 同樣要關（清單第 4 節）；`direct` 模式就直接指到主機。80 與 443 已經轉給 Caddy，
憑證由同一個 Caddy 從 80 埠自動申請。

**加一個網站**（deploy）：

1. 寫檔：`nano /opt/buygo/sites/<名稱>.caddy`。
2. 檢查（用正在部署的那一版映像與它的設定，不動到網站）：

   ```bash
   podman run --rm --env-file /opt/buygo/deploy/env/web.env -v /opt/buygo/sites:/etc/caddy/sites:ro,z "$(sed -n 's/^Image=//p' ~/.config/containers/systemd/buygo-web.container)" caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
   ```

   輸出裡要有 `Valid configuration`，而且結束狀態是 0（`echo $?`）；它後面可能還有一行 Caddy 收尾的紀錄。錯誤訊息裡的檔名可能是壞掉那個檔的**下一個**：少了 `}` 時，Caddy 讀到下一個檔才發現。
3. 套用，網站不中斷；檔案有錯時 Caddy 拒絕，繼續用原本的設定：

   ```bash
   podman exec buygo-web caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile
   ```

4. 確認 BuyGo 與新網站都打得開（`curl -sI https://<網域>`、`curl -sI https://<新網域>`）。拿掉一個網站：刪掉它的檔案，再做第 2、3 步。

**有錯的檔案還是被用上時**（沒有檢查就 `systemctl --user restart buygo-web`、重開機或部署）：Caddy 啟動不了，**BuyGo 也一起停**，經過 Cloudflare 時訪客看到 52x。
systemd 每 5 秒重試一次。部署的話 `deploy.sh` 的檢查等約 90 秒後失敗（`failed: checking https://<網域>`），印出 `buygo-web` 最後幾行紀錄，裡面有 Caddy 說哪裡錯。
把檔案改好或移走之後不用重新部署，幾秒內 `buygo-web` 會自己起來（2026-12-18 在演練試過）。

### 記憶體

主機只有 2 GB。記憶體用完時，倒下的要只有出問題的那個容器，不能是資料庫或整台主機（2026-12-18 決定）。做法有三件：

1. **主機有 2 GiB 的 swap 檔，`vm.swappiness=10`**（清單第 4 節，管理者）。給偶爾的高峰（例如 `dnf-automatic` 更新）與很少用到的記憶體一個去處，核心不必馬上挑一個行程殺掉；swappiness 低，記憶體還夠時盡量不換出去。
2. **API、Caddy、圖片儲存有硬上限，而且不能用 swap**（單元檔的 `Memory=` 與 `PodmanArgs=--memory-swap=`）。超過時核心只在那個容器裡殺行程，systemd 5 秒後重啟它，pod 與其他容器照常。
3. **資料庫沒有上限**（設得太低，被殺的就是最不能停的那一個），改成限制它要用的量：`max_connections=40`、`shared_buffers=128MB`（單元檔的 `Exec=`，compose 的 `command` 相同）。

**預算**（2 GiB 的方案實際可用約 1.9 GiB）。量到的數字是 2026-12-18 在演練主機上看各容器 cgroup 的 `memory.peak`，以及 `memory.stat` 的 anon + shmem（檔案快取可以丟掉，不算）：

| 部分 | 量到的 | 給它的 |
|---|---|---|
| 核心、systemd、sshd、firewalld、journald、Podman（conmon、pasta） | 使用者空間約 80 MiB；核心本身在 Docker 裡量不到 | 約 300 MiB（估計） |
| PostgreSQL | 閒置 84 MiB；36 個連線跑 25 秒的 pgbench：205 MiB（含 128 MB 的 `shared_buffers`） | 不設上限，預期 300 MiB 以內 |
| API | 閒置 11 MiB；同時上傳 8 張最大的圖（4000 萬像素、將近 10 MiB 的 PNG 或 JPEG，用 JSON 傳）：545 MiB；同時 16 張（8 張在排隊）：541 MiB | 上限 768 MiB |
| Caddy（`buygo-web`） | 閒置 18 MiB；8000 個請求、同時 128 個：44 MiB；轉送 16 張大圖時：49 MiB | 上限 128 MiB |
| 圖片儲存（只有[自己存圖片](#自己存圖片)時） | 閒置 105 MiB；收圖時 132 MiB | 上限 256 MiB |
| 合計 | | 約 1.5 GiB，自己存圖片時約 1.75 GiB；其餘給檔案快取與 `dnf` |
| swap | | 2 GiB 的檔案。容器不能用，實際上給主機的程式與 PostgreSQL |

**API 的上限為什麼是 768 MiB**：量到的最高是 545 MiB，裡面有轉檔的 240 MiB 額度（A-16b，最多 4 張同時）、8 個在記憶體裡的上傳請求（每個最多 14 MiB 的 JSON，解開又是一份）與程式本身。
`GOMEMLIMIT=512MiB`（`api/Dockerfile`）是**軟的**限制：Go 用量接近它時更常回收（最多花約一半的 CPU），但真的需要更多時它不會擋，也不會讓程式自己結束；
它只算 Go 自己管的記憶體（[Go 的 GC 指南](https://go.dev/doc/gc-guide)建議再留 5–10%）。所以硬上限要在它上面：768 MiB 比量到的最高多約 40%。擋住失控的是硬上限，不是 `GOMEMLIMIT`。
要調時兩個一起看：硬上限低於 `GOMEMLIMIT`，Go 還沒開始用力回收就會被殺。

**到了上限會怎樣**（2026-12-18 在演練試過：用 drop-in 暫時把上限降到 300 MiB，再同時上傳 8 張大圖）：

- 核心在 API 的容器裡殺掉 `server`（管理者 `journalctl -k` 看得到 `Memory cgroup out of memory: Killed process … (server)`），正在上傳的請求得到 502。
- systemd 記下 `buygo-api.service: A process of this unit has been killed by the OOM killer.`，5 秒後重啟（`RestartSec=5`）；約 5.3 秒後 API 又回答。這段時間首頁（Caddy 的靜態檔）與資料庫一直正常回答：pod 有 `ExitPolicy=continue`，一個容器結束不會帶走其他的。
- 連續被殺 5 次，每次都同樣約 5.3 秒後回來，單元一直是 `active`：單元檔的 `StartLimitIntervalSec=0` 讓 systemd 不限制重啟的次數，所以不會停在 `failed`。代價是一直失控的 API 會每隔幾秒重啟一次，只有紀錄看得出來。
- 新的容器從頭開始健康檢查（`Notify=healthy`：通過才算啟動完成），不會被前一個的失敗次數連累。

**在哪裡看到**（deploy）。沒有另外的通知；`status.sh` 每週列出每個單元的重啟次數，大於 0 就標 ATTENTION（〈[每週看一次](#每週看一次statussh)〉）。原因看紀錄：

```bash
journalctl --user -u buygo-api --since -30d | grep -E 'OOM killer|restart counter'
```

```bash
systemctl --user show buygo-api -p NRestarts
```

`NRestarts` 是上一次有人啟動它（部署、`systemctl --user restart`、重開機）之後，systemd 自己重啟它的次數（健康檢查失敗的也算）；更早的只在紀錄裡。`podman inspect` 的 `OOMKilled` 看不到這件事：重啟後是新的容器，被殺的那個已經刪掉。

**容器的 swap（`--memory-swap`）**：在 cgroup v2 上只給 `--memory` 時，Podman 讓容器再用一樣多的 swap。演練實測（主機有 swap）：上限 100 MiB 的容器寫得進 150 MiB 的資料，其中 52 MiB 在 swap；
`--memory-swap` 設成和 `--memory` 相同時，同樣的 150 MiB 直接被殺，swap 用 0。所以有了主機的 swap，沒有這個設定的話失控的 API 會先往硬碟換、拖慢整台主機，最後才被殺。
主機沒有 swap 時兩種設定的結果一樣。Quadlet 沒有這個設定的鍵（[podman-container.unit(5)](https://docs.podman.io/en/latest/markdown/podman-container.unit.5.html) 只有 `Memory=`），所以用 `PodmanArgs=`；改上限時兩個數字一起改。

**PostgreSQL 的兩個設定**：

- `max_connections=40`（預設 100）。每個連線是一個行程，各要幾 MB，排序與雜湊再各用到 `work_mem`（預設 4 MB）。分法：API 每個行程最多 20 個（`DB_MAX_OPEN_CONNS`，預設 20），其餘給部署的 `migrate`、`backup.sh` 的 `pg_dump`、`restore.sh`、`admin` 與你自己的 `psql`。
  `DB_USER` 是資料庫的超級使用者，`superuser_reserved_connections`（3 個）它也用得到，所以 40 就是全部。用完時新的連線被拒絕（`too many clients already`），已經連上的不受影響。[API 開多份](#api-開多份)時要重算。
- `shared_buffers=128MB`：和 PostgreSQL 的預設相同，寫出來是因為它在預算裡。官方建議專用的主機給記憶體的 25%（[說明](https://www.postgresql.org/docs/current/runtime-config-resource.html)）；這台主機還要跑 API，資料也小，作業系統的檔案快取一樣會快取資料表。
- 改了它們，`deploy.sh` 會重啟資料庫（單元檔變了），網站中斷幾秒。

**主機那幾步的依據**（清單第 4 節）：

- swap 檔用 `dd` 建，不用 `fallocate`：[swapon(8)](https://man7.org/linux/man-pages/man8/swapon.8.html) 說用 `fallocate` 預先配置的檔案能不能當 swap 要看檔案系統，最通用的做法是 `dd`。AlmaLinux 10 的雲端映像預設是 XFS（另有 ext4 的版本，見它們的 [kickstart](https://github.com/AlmaLinux/cloud-images/blob/main/http/almalinux-10.gencloud-x86_64.ks)），主機商的映像可能不同，`dd` 兩種都適用。
  Red Hat 的 RHEL 10 swap 說明這次讀不到（HTTP 403）：2 GiB 的大小、`/etc/fstab` 那一行與 `vm.swappiness=10` 是一般 Linux 的做法，不是讀到的說明。swappiness 的意義見[核心的說明](https://www.kernel.org/doc/html/latest/admin-guide/sysctl/vm.html)（0 到 200，預設 60）。
- 上限要生效，`deploy` 的 systemd 要拿得到 cgroup 的記憶體控制器。AlmaLinux 10.3 的 `user@.service` 本來就有 `Delegate=pids memory cpu`（2026-12-18 在演練的 systemd 257 上看到）；沒有時照 [Podman 的 troubleshooting](https://github.com/containers/podman/blob/main/troubleshooting.md) 加 drop-in。
- `systemd-oomd`：`almalinux/10-init` 沒有裝它，但 AlmaLinux 10 的套件庫有 `systemd-oomd`，**裝了就預設啟用**（系統的 preset 有 `enable systemd-oomd.service`），而且套件自帶設定讓每一個 slice（包括 `deploy` 的 systemd 裡放容器的那個）在記憶體壓力超過 80% 持續 20 秒時由它處理（`ManagedOOMMemoryPressure=kill`；2026-12-18 在 AlmaLinux 10.3 的容器裡裝起來看到）。
  它一次殺掉整個 cgroup 的所有行程（[systemd-oomd](https://www.freedesktop.org/software/systemd/man/latest/systemd-oomd.service.html)），挑的時候不管哪個容器最不能停，可能挑中資料庫的單元。上面的分工已經讓失控的容器自己被殺，所以建議停用它。

演練做得到的部分它都做（第 4 節的檢查、部署後確認上限）；**swap 那一步演練沒有做**：容器裡開關 swap 會動到整台 Docker 主機。

### 本機與正式環境要一起改的地方

本機與 CI 的端對端用 compose，正式環境用 Quadlet。路徑、標頭、請求大小（`site.conf`）與 Caddy 的映像（`proxy.Dockerfile`）是共用的；
下面這些兩邊各寫一次，改一邊就要改另一邊：

| 項目 | 本機 | 正式環境 |
|---|---|---|
| PostgreSQL 的版本與資料目錄 | `docker-compose.yml` 的 `db` | `quadlet/buygo-db.container` |
| API 的啟動指令 | `docker-compose.yml` 的 `api` | `quadlet/buygo-api.container` |
| 健康檢查失敗時重啟 API（`HealthOnFailure=kill`） | 沒有對應的設定：compose 的 `api` 沒有健康檢查、沒有 `restart` | `quadlet/buygo-api.container` |
| API 的環境變數 | `.env.example`、`docker-compose.yml` | `.env.production.example`、`lib.sh` 的 `write_env`（與 `KNOWN_SETTINGS`） |
| Caddy 的環境變數（圖片網址與儲存桶、連結預覽用的網站網址 `BUYGO_SITE_ORIGIN`） | `docker-compose.yml` 的 `proxy` | `lib.sh` 的 `write_env` |
| 啟動前檢查設定（`admin check-config`） | 不需要：本機的設定是開發者自己改的，API 起不來時馬上看得到；API 啟動時照樣做同一個檢查 | `deploy.sh`、`check-settings.sh` |
| 圖片儲存的映像與指令、建立儲存桶 | `docker-compose.yml` 的 `storage`、`storage-init` | `quadlet/buygo-storage.container`、`deploy.sh` 的 `prepare_bucket`（SeaweedFS 的映像標籤也要和 `api/internal/testutil/s3test` 相同） |
| aws-cli 映像的標籤 | `docker-compose.yml` 的 `storage-init` | `deploy.sh` 的 `aws_image`、`lib.sh` 的 `AWS_CLI_IMAGE` |
| 新增一個容器 | `docker-compose.yml` | 新的 `quadlet/*.container`，並加進 `deploy.sh` 的清單、`status.sh` 的 `names` 與 `units`；它有自己的設定檔時再加 `lib.sh` 的 `write_env` |
| PostgreSQL 的設定（`max_connections`、`shared_buffers`） | `docker-compose.yml` 的 `db` 的 `command` | `quadlet/buygo-db.container` 的 `Exec=` |
| 記憶體上限（〈[記憶體](#記憶體)〉） | 不設：本機與 CI 不需要，設了只會讓本機的測試多一種失敗 | `quadlet/buygo-api.container`、`buygo-web.container`、`buygo-storage.container` 的 `Memory=` 與 `PodmanArgs=--memory-swap=` |
| 部署時指名的映像（digest） | 不需要：本機與 CI 的端對端自己建映像，不經過登錄庫 | `.github/workflows/images.yml`（輸出 digest）、`deploy.yml`（傳給主機）、`ci-entry.sh`（檢查格式）、`deploy.sh`（拉、比對）、`rehearsal/up.sh`（演練） |
| 寄通知信（`BUYGO_SMTP_*`、`BUYGO_MAIL_*`） | `.env.example`（本機預設不寄） | `.env.production.example`、`lib.sh` 的 `KNOWN_SETTINGS`；`restore.sh` 把備份裡沒寄的通知標成不寄 |
| 備份完成的通知（`BUYGO_BACKUP_PING_URL`） | 不需要：本機不跑備份 | `.env.production.example`、`lib.sh` 的 `KNOWN_SETTINGS` 與 `backup_ping`；`write_env` 不把 `BUYGO_BACKUP_*` 傳進 `api` |
| 補做封面的 JPEG 副本（`admin make-previews`） | `docker compose -f deploy/docker-compose.yml exec api admin make-previews` | `podman exec buygo-api admin make-previews`（沒有包裝的腳本） |
| 清掉沒人用的圖片（`admin prune-images`） | 沒有包裝的腳本：`docker compose -f deploy/docker-compose.yml exec api admin prune-images`（本機沒有備份，不要加 `--last-backup`） | `prune-images.sh`、`lib.sh` 的 `prune_last_backup`；`restore.sh` 寫 `prune-hold` |
| 同一個 Caddy 上的其他網站（`/opt/buygo/sites/`） | 不需要：本機用 `Caddyfile`，沒有 `import` 這個資料夾 | `Caddyfile.prod` 的 `import`、`quadlet/buygo-web.container` 的 `Volume=`、`deploy.sh` 建資料夾 |

### 在本機演練

改了單元檔、腳本、`Caddyfile.prod` 或防火牆之後，用這個在自己電腦上走一遍。它在 Docker 裡起一台有 systemd 的 AlmaLinux，
照清單設好使用者與防火牆，拿目前的工作目錄建映像並部署上去；旁邊有代替 ghcr.io 與 R2 的容器，`cloudflare` 模式再加一個代替 Cloudflare 的。需要本機的 80 與 443 沒有人用，約 5 分鐘：

```bash
deploy/rehearsal/up.sh cloudflare
```

不經過 Cloudflare 的做法用 `direct` 取代 `cloudflare`；後面再加 `own-storage` 就演練[自己存圖片](#自己存圖片)。之後瀏覽器開 `https://buygo.localhost`（憑證是自己簽的）。
部署和正式環境一樣經過只能部署的金鑰（`/root/deploy-key`）與 `ci-entry.sh`；單元檔與腳本來自演練建的映像。以 `deploy` 執行腳本，和正式環境一樣從管理者（這裡是 root）：

```bash
docker exec -it buygo-rehearsal-host sudo -iu deploy
```

再部署一次（例如改了 `.env` 之後），和 Deploy workflow 送的一樣，要帶兩個映像的 digest（`up.sh` 開頭推映像時印出 `pushed buygo-api sha256:…, buygo-web sha256:…`；
之後也能從登錄庫問：`curl -sI -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.v2+json' http://localhost:5055/v2/hatsubosi/buygo-web/manifests/$(git rev-parse HEAD)` 的 `Docker-Content-Digest`）：

```bash
docker exec buygo-rehearsal-host ssh -n -i /root/deploy-key deploy@localhost "deploy $(git rev-parse HEAD) <web 的 digest> <api 的 digest>"
```

`up.sh` 部署之後會試三件事，不對就停：沒有 digest 的要求被拒絕（結束碼 2）；把 web 映像的標籤推成另一份映像後，同一個要求以結束碼 1 失敗、訊息裡有兩個 digest、網站還是原來那一版；
標籤推回去後再部署一次成功，然後在主機上只給雜湊跑 `deploy.sh`，確認它用 `deployed.log` 裡的 digest 退回。

改了腳本或單元檔要重新部署時，先 `down.sh` 再 `up.sh`：它們在映像裡，映像只在 `up.sh` 建。

`https://other.localhost` 是另一個網站：主機上一個暫時的 web 伺服器（9090 埠），經過 `/opt/buygo/sites/other.caddy`
（〈[同一個 Caddy 上的其他網站](#同一個-caddy-上的其他網站)〉），所以這個擴充點每次演練都會走到。
`up.sh` 會停掉那個伺服器打一次，要得到 502、而且 `buygo-web` 的紀錄裡有 error 等級的一行，再把伺服器開回來。

每週的 Cloudflare 位址工作（〈[Cloudflare 的位址](#cloudflare-的位址)〉）照清單裝好、啟用，`up.sh` 最後手動跑一次，要看到 `unchanged`（`direct` 是 `skipped`）。
`cloudflare` 模式下它不抓真的 Cloudflare，而是抓代替 Cloudflare 的容器：主機上的 `/etc/buygo/cloudflare-ips-source`（root 的檔案，**只有演練有**）
指定三個 https 網址與用來檢查憑證的 CA。它仍然只用 HTTPS、仍然檢查憑證與內容；`deploy` 改不了它。要換它發布的清單，再跑一次工作：

```bash
deploy/rehearsal/source.sh /路徑/清單.txt
docker exec buygo-rehearsal-host systemctl start buygo-cloudflare-ips.service
docker exec buygo-rehearsal-host journalctl -t buygo-cloudflare-ips -n 1 -o cat
```

〈[記憶體](#記憶體)〉的步驟：`up.sh` 照清單確認 `deploy` 的 systemd 拿得到記憶體控制器、`systemd-oomd` 沒在跑，部署後確認各容器的上限與資料庫的兩個設定，不對就停。
swap 檔與 `vm.swappiness` 不做：在容器裡做會改到整台 Docker 主機。要試上限到了會怎樣，用 drop-in 暫時降低 API 的上限
（`~/.config/containers/systemd/buygo-api.container.d/test.conf` 寫 `[Container]`、`Memory=300m`、`PodmanArgs=--memory-swap=300m` 三行，`systemctl --user daemon-reload`，`systemctl --user restart buygo-api`），試完刪掉那個資料夾再做一次後兩步。

`up.sh` 部署之後跑 `check-settings.sh`，要印出 `settings ok`，也不能在 `/tmp` 留下檔案。
`up.sh` 最後照清單做第一次備份，再跑 `status.sh`（網站那一項改連主機上的 Caddy，因為演練的主機連不到自己的公開網址；憑證那一項不要求天數，因為演練的 Caddy 自己簽的憑證只有 12 小時），要印出 `all ok`，不是的話 `up.sh` 失敗。
接著走一遍清圖片：空的資料庫上 `prune-images.sh` 要拒絕；放一筆引用、備份後，只看報告與 `--apply` 都結束狀態 0；`restore.sh` 之後暫停是 pending，API 停著時 `--apply` 失敗、暫停不變，
部署後成功的 `--apply` 記下時間、下一次說還不到 15 天；最後 `status.sh` 仍要 `all ok`。沒有演練到的是圖片真的搬動與刪除（API 的測試做）和自己存圖片時的 `restore-images.sh`。
演練不到的是主機掛掉時沒有人通知你，以及 `status.sh` 看不到真的備份桶。

演練的網路用文件用的 `198.51.100.0/24`：代替 Cloudflare 的容器的位址在清單裡，私有範圍會被拒絕。

用完移除：

```bash
deploy/rehearsal/down.sh --images
```

不加 `--images` 時，`down.sh` 只移除容器、它們的 volume 與網路；**`up.sh` 在你電腦上建出來的映像 `localhost:5055/hatsubosi/buygo-api` 與 `buygo-web`（每個提交一份）會留著**，
下一次 `up.sh` 可以沿用它們的層、比較快。要連它們一起刪就加 `--images`（它只刪這兩個名字開頭的映像，下一次 `up.sh` 要重建，多幾分鐘）。
兩種都不刪的是拉下來的公開映像（almalinux、registry、seaweedfs、caddy、aws-cli）：那是 Docker 的快取，不是演練建的。
`second-host.sh` 中間叫的是不加 `--images` 的那一種。

演練不到的：真的 Cloudflare、真的憑證、SELinux、實體重開機、swap。

換主機的整套步驟用 `deploy/rehearsal/second-host.sh` 演練（〈[換主機或主機全毀時](#換主機或主機全毀時)〉）：它在跑著的演練上做一筆「之前」的資料、備份、把備份檔取到你的電腦、再做一筆「之後」的資料，然後 `down.sh` 毀掉主機、`up.sh` 建一台全新的（新的隨機密鑰），只用那個備份檔照步驟還原，（也照步驟設好 crontab、讀回 `crontab -l`，最後刪掉兩個 `.dump`〔你放上去的那個，與 `restore.sh` 留下的 `before-restore-<時間>.dump`〕並確認一個都不剩），最後印出 `PASS` 或 `FAIL`。約 13 分鐘，要先 `up.sh cloudflare`（或 `direct`），並用同一個參數：`deploy/rehearsal/second-host.sh cloudflare`。這些在 [launch-checklist.md](launch-checklist.md) 各有確認項目。
