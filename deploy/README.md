# deploy — 本機的「與正式相同的組合」與正式環境

前半是本機的組合；正式環境的部署、備份、還原在〈[正式環境](#正式環境)〉。

| 檔案 | 用途 |
|---|---|
| `docker-compose.yml`、`Caddyfile` | 本機的組合（從原始碼建置） |
| `quadlet/`、`Caddyfile.prod` | 正式環境：Podman 由 systemd 管理的單元檔，拉已建好的映像；自動憑證 |
| `site.conf` | 兩邊共用的網站規則：路徑、標頭、請求大小上限 |
| `deploy.sh`、`backup.sh`、`restore.sh`（共用 `lib.sh`） | 在主機上部署、備份、還原 |
| `.env.example`、`.env.production.example` | 設定檔範本（本機、正式） |
| `firewall.sh`、`cloudflare-ips.txt` | 主機的防火牆，與 Cloudflare 的位址清單 |
| `rehearsal/` | 在本機演練正式部署：起一台 AlmaLinux 主機並部署上去 |

`docker-compose.yml` 一個指令跑起 PostgreSQL 19、API、反向代理（Caddy）與圖片用的物件儲存（SeaweedFS，代替正式環境的 R2）。
瀏覽器開的網站只有一個來源 `http://localhost:8000`：

| 路徑 | 去哪裡 |
|---|---|
| `/api/*` | API，**由反向代理去掉 `/api` 前綴**（API 本身把 Connect 服務掛在根路徑，例如 `/buygo.v1.GroupBuyService/ListGroupBuys`） |
| `/auth/*` | API，路徑不變 |
| 其他 | 前端的靜態檔；找不到的路徑回 `index.html`，讓前端路由處理 |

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
團購另外放了三張訂單：「日本零食團購」裡 `user2`、`user3`、`user4` 各一張，數量與下單時間都不同，其中 `user2` 已回報一筆待確認的轉帳付款。這些訂單也被推進到不同的到貨狀態（海鮮杯麵到貨不齊）、有一筆費用、`user3` 一筆加減項、`user4` 一筆已確認的現金付款，供 e2e 流程 2、3 使用。
公告放了三則：首頁看得到兩則（其中一則置頂），另一則一週後才開始，只有「系統管理 → 公告」看得到。
活動放了 organizer1 的「週末桌遊聚會」（報名中，入場、午餐便當、紀念骰子三個項目，其中紀念骰子名額 2 個已被報滿；兩級優惠：2 個項目折 50、3 個項目折 120），`user1`、`user2`、`user3` 各一筆報名，`user1` 的入場已有一位到場；`user4`、`user5` 沒有報名，供 e2e 流程 4 使用。

啟動順序：`db` 健康檢查通過 → `migrate`（`migrate up`，跑完就結束）；`storage` 健康檢查通過 → `storage-init`（跑完就結束）；
兩個都成功 → `api` → `proxy`。
`migrate` 失敗時 `api` 不會啟動，用 `docker compose -f deploy/docker-compose.yml logs migrate` 看原因。

**2026-12-14 以前建立的本機資料庫要整個重建**：遷移檔合併成一份（`api/migrations/00013_baseline.sql`）之後，
goose 的版本表對不上舊的遷移檔，`migrate` 會停在 `relation "users" already exists`，`api` 不啟動。
重建會刪掉這組的所有資料與圖片（獨立的一組，下面每個指令都加上 `-p <名稱> --env-file <檔案>`）：

```bash
docker compose -f deploy/docker-compose.yml down -v
docker compose -f deploy/docker-compose.yml up --build -d          # 會先跑 migrate up
docker compose -f deploy/docker-compose.yml run --rm api seed      # 需要示範資料時
```

停止：`docker compose -f deploy/docker-compose.yml down`（資料留在 volume `buygo_db_data`；加 `-v` 會刪掉資料）。

## 設定

- 密碼與金鑰只放在 `deploy/.env`，不進版控（根目錄 `.gitignore` 忽略 `.env`）。
- 對外的連接埠與設定檔都能換，預設值照上面：`BUYGO_SITE_PORT`（網站，8000）、`BUYGO_STORAGE_PORT`（物件儲存，8333）、
  `DB_PUBLISH_PORT`（給本機 `go run` 用的資料庫，5432）、`BUYGO_ENV_FILE`（`migrate`、`api` 讀的設定檔，`.env`）。
  改了網站連接埠，`BUYGO_SITE_ORIGIN` 要跟著改（跨來源規則與登入回呼都用它）。物件儲存在容器裡外用同一個連接埠，
  因為上傳網址的簽章包含主機與連接埠。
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

## 圖片儲存（SeaweedFS）

- `storage` 是 S3 相容的 SeaweedFS（映像與 `api/internal/testutil/s3test` 相同），只在 `127.0.0.1:8333`（或 `BUYGO_STORAGE_PORT`）開放。
  它用 `.env` 的 `BUYGO_S3_ACCESS_KEY_ID`、`BUYGO_S3_SECRET_ACCESS_KEY` 當自己的金鑰，本機填什麼都可以。
- 瀏覽器與 API 都用 `storage.localhost:8333` 連它：瀏覽器把 `*.localhost` 送到本機，compose 網路裡則有同名的別名指到 `storage`。
  上傳網址的簽章包含主機名稱，兩邊用同一個名稱，API 簽的網址瀏覽器才能直接用。Chrome、Firefox 會解析 `*.localhost`；
  Safari 不一定，本機測上傳請用前兩者。
- `storage-init` 每次啟動都會（重複執行也安全）：建立 `BUYGO_S3_BUCKET`、開放任何人讀取物件（圖片的公開網址就是
  `http://storage.localhost:8333/<桶名>/<物件鍵>`）、設跨來源規則只允許 `BUYGO_SITE_ORIGIN` 用 `PUT` 上傳（請求標頭 `Content-Type`、`If-None-Match`）。
  其他來源的預檢請求會被拒絕（403）。用 `ng serve`（`http://localhost:4200`）測上傳時，先跑一次
  `docker compose -f deploy/docker-compose.yml run --rm -e BUYGO_SITE_ORIGIN=http://localhost:4200 storage-init`（規則只留最後一次的來源）。
- 圖片留在 volume `buygo_storage_data`。正式環境用 R2，見〈[正式環境](#正式環境)〉。

## 前端開發（`ng serve`）

資料庫照上面用 compose 跑（`db` 只在 `127.0.0.1:5432` 開放給本機），API 與前端在本機跑：

```bash
cd api && cp .env.example .env    # DB_PASSWORD 與 deploy/.env 相同
go run ./cmd/migrate up && go run ./cmd/server
cd web && npm start               # http://localhost:4200，/api 與 /auth 轉到 localhost:8080
```

前端的 `apiUrl` 在所有環境都是 `/api`，所以瀏覽器永遠只對同一個來源發請求。

## 正式環境

一台 AlmaLinux 10 主機，用 Podman 跑三個容器：`buygo-db`（PostgreSQL 19）、`buygo-api`、`buygo-web`（Caddy 加上前端的靜態檔）。

```
訪客 →（Cloudflare →）主機 80／443 → firewalld 轉到 8080／8443 → Podman → Caddy（容器內 80／443）→ API → 資料庫
```

- **不用 root**：容器屬於一般使用者 `deploy`，由這個使用者的 systemd 管理（Quadlet，單元檔在 `quadlet/`）。
  開了 linger，所以沒有人登入、主機重開之後也會自己跑起來；容器掛掉會自動重啟。
- **三個容器在同一個 pod**，共用網路，互相用 `127.0.0.1` 連。不能改成各自一個容器加自訂網路：不用 root 的 Podman 在自訂網路上
  會把連線來源換成它自己的位址，Caddy 就認不出連線是不是來自 Cloudflare（2026-12-17 在 Podman 6.1 上實測），流量限制也會把所有人算成同一個。
- **建議經過 Cloudflare 的代理，這時只有它連得進來**：防火牆的 80 與 443 只接受 `cloudflare-ips.txt` 裡的位址。Caddy 也只相信這些位址說的訪客位址
  （`CF-Connecting-IP`），再把它交給 API 的流量限制器。清單由 GitHub Actions 的 `Cloudflare addresses` 每週比對；變紅時更新這個檔、重新部署，
  並把它複製到主機再跑一次 `firewall.sh cloudflare`。
  不用 Cloudflare 也可以，見〈[不經過 Cloudflare](#不經過-cloudflare)〉。
- 映像由 GitHub Actions 的 `Images` 在每次推送到 `main` 後建置，推到 `ghcr.io/hatsubosi/buygo-api` 與 `ghcr.io/hatsubosi/buygo-web`，
  標籤是**完整的提交雜湊**（40 個字元），沒有 `latest`。
- 憑證由 Caddy 自動申請與更新（Let's Encrypt，從 80 埠驗證），`http://` 會轉到 `https://`。
- `api` 只跑一份；要開多份見〈[API 開多份](#api-開多份)〉。
- 主機上的檔案都在 `/opt/buygo/deploy/`（`deploy.yml` 與單元檔寫死這個路徑）：單元檔、腳本、`.env`，以及執行時產生的
  `env/`（從 `.env` 分給各容器的設定）、`deployed.log`、`backup.log`。

### 不經過 Cloudflare

網域不在 Cloudflare、架測試機、或不想用它的時候，訪客可以直接連到主機。程式、Caddy 與部署腳本都不用改，`.env` 也沒有要切換的設定；
照 [launch-checklist.md](launch-checklist.md) 做，只換掉這幾項：

| 清單裡的項目 | 改成 |
|---|---|
| 第 1 節：把網域加進 Cloudflare、改 nameserver | 跳過，DNS 留在原本的地方 |
| 第 3 節：R2 的圖片桶接自訂網域 | 自訂網域要求網域在同一個 Cloudflare 帳號。不在的話改用別家 S3 相容的儲存服務（要能公開讀取、能設跨來源規則），端點填 `BUYGO_S3_ENDPOINT`，區域填 `BUYGO_S3_REGION`，第 6 節的 `BUYGO_IMAGE_PUBLIC_BASE_URL` 填那家給的公開讀取網址（要 https）。只在本機的 SeaweedFS 上測過，別家沒有測過 |
| 第 4 節：設定防火牆 | `sudo bash ~/firewall.sh direct`：80 與 443 對所有人開放，`rich rules` 一樣是四條，但沒有 `source` |
| 第 4 節：Cloudflare 的加密模式與各項功能 | 跳過 |
| 第 4 節：新增 A 記錄 | 在你的 DNS 服務新增，直接指到主機的 IP；`dig +short <網域>` 要回傳主機的 IP。DNS 在 Cloudflare 的話選「僅 DNS」 |
| 第 8 節：確認憑證 | 不會有 `cf-ray` 這一行；憑證還沒好時是連線錯誤，不是 525／526 |
| 第 8 節：確認繞過 Cloudflare 連不到主機 | 80 與 443 會開著；8080、8443、5432 仍然不能開 |
| 第 9 節：上線檢查 | 不加 `SITE_PROXY=cloudflare`；最後一行是 `8 passed` |

少了什麼：主機的位址是公開的，沒有人幫忙擋攻擊流量，靜態檔也沒有 CDN。兩種做法之後可以互換：DNS 改好後用另一個字再跑一次 `firewall.sh`。

**測試機**用同一套做法，但要有自己的網域、儲存桶與金鑰，不要和正式環境共用。登入只申請一、兩家也可以：另外幾家的 `.env` 留空就不啟用，
上線檢查加上 `LOGINS=google` 這樣的清單；清單第 6 節的「沒有輸出」會改成只印出留空的那幾個，第 9 節的 `/auth/providers` 只列出有啟用的。只想用假登入試功能的話，用本機的 compose 就好；正式的腳本不允許假登入，
而 compose 那一組不可以開到公開網路：任何人都能用假登入變成系統管理員。

### API 開多份

程式可以同時跑多份，接同一個資料庫：登入狀態、權限、訂單與名額都以資料庫為準，不需要把同一個人固定到同一份。
這裡的單元檔與 `deploy.sh` 只跑一份；要開多份得自己安排（例如多台主機或 Kubernetes），並注意：

- **設定要一樣**，尤其是 `BUYGO_COOKIE_KEY`：登入從一份開始、在另一份完成時要用它驗證。
- **遷移先跑一次**（`migrate up`），再換上新版；伺服器自己不會跑遷移。
- **兩個上限會變鬆**：每日上傳次數（每人 100 次）與流量限制（每個位址預設每秒 100 次，`RATE_LIMIT_RPS`、`RATE_LIMIT_BURST`）記在各自的記憶體裡，
  開 N 份時最多變成 N 倍，重新啟動就歸零。要嚴格共用時，照 `api/internal/adapter/memory` 的方法用資料庫或 Redis 寫一份，在 `api/cmd/server/main.go` 換掉。
- **每天的清除工作**（過期的登入與邀請、封存 90 天的個人資料）每份都會跑，同時跑也沒關係。
- **前面的代理**要把請求分給每一份（Caddy 是在 `site.conf` 的 `reverse_proxy` 列出全部），而且仍然只能有一層把訪客位址放進 `X-Forwarded-For`。
- **資料庫的連線數**要夠所有份一起用。

2026-12-17 在本機開兩份、由 Caddy 輪流分配，端對端流程全部通過。

### 本機與正式環境要一起改的地方

本機與 CI 的端對端用 compose，正式環境用 Quadlet。路徑、標頭、請求大小（`site.conf`）與 Caddy 的映像（`proxy.Dockerfile`）是共用的；
下面這些兩邊各寫一次，改一邊就要改另一邊：

| 項目 | 本機 | 正式環境 |
|---|---|---|
| PostgreSQL 的版本與資料目錄 | `docker-compose.yml` 的 `db` | `quadlet/buygo-db.container` |
| API 的啟動指令與健康檢查 | `docker-compose.yml` 的 `api` | `quadlet/buygo-api.container` |
| API 的環境變數 | `.env.example`、`docker-compose.yml` | `.env.production.example`、`deploy.sh` 的 `write_env` |
| Caddy 的環境變數（網址、R2 端點） | `docker-compose.yml` 的 `proxy` | `deploy.sh` 的 `write_env` |
| 新增一個容器 | `docker-compose.yml` | 新的 `quadlet/*.container`，並加進 `deploy.sh` 的清單 |

### 設定

範本是 `.env.production.example`，放在主機的 `/opt/buygo/deploy/.env`，權限 `600`。各變數的意思以 A-13 的表為準
（`docs/wayfinder/impl/algorithms.md`）。

| 變數 | 用途 |
|---|---|
| `APP_ENV` | 固定是 `production` |
| `BUYGO_SITE_ORIGIN` | 網站網址 `https://<網域>`，結尾沒有斜線；也是 Caddy 申請憑證的網域 |
| `BUYGO_CONTACT_URL` | 訪客怎麼聯絡你：表單或社群頁的 `https` 網址，公開顯示在隱私權政策與服務條款 |
| `BUYGO_COOKIE_KEY` | 簽登入流程 cookie 的金鑰（`openssl rand -base64 32`） |
| `DB_USER`、`DB_NAME`、`DB_PASSWORD`、`DB_SSLMODE` | 資料庫；密碼只在第一次建立資料庫時生效 |
| `BUYGO_S3_ENDPOINT` | R2 的端點 `https://<帳號 ID>.r2.cloudflarestorage.com`；圖片與備份共用 |
| `BUYGO_S3_REGION` | 不用設（`auto`，R2 的值） |
| `BUYGO_S3_BUCKET`、`BUYGO_S3_ACCESS_KEY_ID`、`BUYGO_S3_SECRET_ACCESS_KEY` | 圖片桶，與只能讀寫這個桶的金鑰 |
| `BUYGO_IMAGE_PUBLIC_BASE_URL` | 圖片桶自訂網域的網址，結尾沒有斜線；一定要 `https` |
| `BUYGO_BACKUP_S3_BUCKET`、`BUYGO_BACKUP_S3_ACCESS_KEY_ID`、`BUYGO_BACKUP_S3_SECRET_ACCESS_KEY` | 備份桶與它自己的金鑰；只有 `backup.sh` 用，不會傳進 `api` |
| `BUYGO_DISCORD_CLIENT_*`、`BUYGO_LINE_CLIENT_*`、`BUYGO_GOOGLE_CLIENT_*` | 三家登入的 ID 與密鑰；回呼網址是 `<BUYGO_SITE_ORIGIN>/auth/<discord｜line｜google>/callback` |
| `BUYGO_DEFAULT_TIME_ZONE`、`BUYGO_DB_LOG_LEVEL`、`BUYGO_IMAGE_REGISTRY` | 選填；最後一個是映像從哪裡拉，沒設是 `ghcr.io/hatsubosi` |

不要設 `BUYGO_DEV_LOGIN`（設了 API 會拒絕啟動）。值照字面使用：不要加引號（腳本會拒絕），後面也不要接註解。

GitHub 儲存庫的 Actions secrets（只給「Deploy」用，備份金鑰不放這裡）：

| 名稱 | 內容 |
|---|---|
| `DEPLOY_SSH_TARGET` | `deploy@<主機 IP>`（經過 Cloudflare 時網域連不到主機的 SSH） |
| `DEPLOY_SSH_KEY` | 部署專用的 SSH 私鑰 |
| `DEPLOY_KNOWN_HOSTS` | 主機的公鑰，`ssh-keyscan <主機 IP>` 的輸出（先在主機上核對指紋） |

### 兩個 R2 儲存桶

- **圖片桶**：接自訂網域供公開讀取。跨來源規則（Bucket → Settings → CORS Policy）只允許本站上傳：

  ```json
  [
    {
      "AllowedOrigins": ["https://<網域>"],
      "AllowedMethods": ["PUT"],
      "AllowedHeaders": ["content-type", "if-none-match"],
      "MaxAgeSeconds": 3600
    }
  ]
  ```

- **備份桶**：私有，不開公開讀取、不接自訂網域。備份裡有收件人的姓名、電話與地址，**絕對不要和圖片放同一個桶**。
  在 Settings → Object Lifecycle Rules 加一條「14 天後刪除」；腳本不刪舊檔。R2 通常在到期後 24 小時內刪除。
- 兩把金鑰都選「Object Read & Write」並各自只限定一個桶。R2 沒有「只能寫」的權限
  （[官方說明](https://developers.cloudflare.com/r2/api/tokens/)），所以主機上的備份金鑰也能讀取與刪除備份桶裡的檔案。

### 第一次部署

從買網域、開帳號到上線後確認的完整清單在 [launch-checklist.md](launch-checklist.md)，照它做；這裡只說明主機上各部分為什麼這樣設。

- 使用者 `deploy` 是一般帳號，沒有 sudo。`loginctl enable-linger deploy` 讓它的 systemd 在開機時啟動。
- `firewall.sh` 由有 sudo 的管理者執行，放在管理者自己的家目錄，**不要**從 `/opt/buygo/deploy/` 執行：那裡的檔案 `deploy` 改得了。
  一般使用者不能開 1024 以下的埠，所以 Podman 用 8080 與 8443，由防火牆轉過去；這兩個埠本身從外面連不到。
- 映像是私有的時候，`deploy` 要先 `podman login ghcr.io`，密碼填只有 `read:packages` 權限的 classic token（ghcr.io 只接受 classic）。
  要加 `--authfile ~/.config/containers/auth.json`，登入才會留到重開機之後。
- 部署由 GitHub 的 Actions → Deploy → Run workflow 執行，填入 `main` 上的完整提交雜湊。它會確認這個提交在 `main` 上、
  對同一個提交跑完端對端流程，然後把單元檔與腳本複製到主機，執行 `deploy.sh <雜湊>`。
- 把自己升成系統管理員（`admin promote` 的用法見 `api/README.md`）：`podman exec buygo-api admin promote <使用者 ID>`。
- 備份用 `deploy` 的 crontab，時間是主機的時區：

  ```
  15 19 * * * /opt/buygo/deploy/backup.sh >> /opt/buygo/deploy/backup.log 2>&1
  ```

### 日常部署與退回上一版

等 `Images` 把映像推上去之後，一樣用 Actions 的 Deploy。`deploy.sh` 依序做：

1. 拉三個映像。失敗就停，什麼都沒變。
2. `migrate up`。失敗就停，**不重啟**，舊版與它的設定都不動。
3. 換上新的單元檔，重啟 `buygo-api` 與 `buygo-web`，等 API 的健康檢查通過。換的時候網站會中斷幾秒。
   資料庫只有在它的單元檔或 pod 有變時才重啟。
4. 在主機上經過 Caddy（8443）檢查首頁與 `/auth/providers`（含憑證），並確認 `"dev_login":false`。

部署後再從自己的電腦跑一次上線檢查（`web/e2e/smoke.spec.ts`，不登入、不寫入資料）：`cd web && SITE_PROXY=cloudflare BASE_URL=https://<網域> npm run e2e`（不經過 Cloudflare 就拿掉 `SITE_PROXY`）。

每次的結果記在 `deployed.log`。失敗時會印出上一個成功的標籤；**退回上一版就是用那個標籤再跑一次**：

```bash
/opt/buygo/deploy/deploy.sh <上一版的完整雜湊>
```

遷移檔只往後加，所以退回程式不必退回資料庫。第 3、4 步失敗時新版已經換上去，要自己決定退回或修設定。
`.env` 改了之後也是用同一個標籤再跑一次 `deploy.sh`。

看狀況（用 `deploy` 登入）：

```bash
podman ps
```

```bash
podman logs --tail 100 buygo-api
```

```bash
systemctl --user status 'buygo*'
```

- 全部停掉、全部啟動：`systemctl --user stop buygo-pod`、`systemctl --user start buygo-pod`。不要用 `podman stop`，systemd 會再把它啟動。
- PostgreSQL 的小版更新：`deploy.sh` 每次都會拉新的映像，但資料庫不會因此重啟；`systemctl --user restart buygo-pod` 或主機重開之後才換上。
- 舊版的映像會一直留在主機上，磁碟不夠時刪掉 30 天前的：`podman image prune -a --filter until=720h`。

### 備份與還原

`backup.sh` 匯出整個資料庫（`pg_dump` 的 custom 格式，本身已壓縮），先完整存成暫存檔並確認讀得出來，再上傳成
`buygo-<UTC 時間>.dump`。任何一步失敗都會以非 0 結束，並在 `backup.log` 留下 `backup FAILED`；沒有另外的通知，請偶爾看一下。
圖片不在備份裡（它們本來就在 R2）。

還原會**取代整個資料庫**：

1. 從 Cloudflare 後台下載要用的 `.dump`（或臨時開一把唯讀金鑰，用完就刪），複製到主機。
2. 執行，並照提示輸入 `RESTORE`：

   ```bash
   /opt/buygo/deploy/restore.sh /路徑/buygo-20270101T191500Z.dump
   ```

   它會停掉 API，先把現在的資料存成 `before-restore-<時間>.dump`，再把備份匯入空的資料庫（整份成功或整份不做）。
   匯入失敗時資料庫是空的，用同一個指令把 `before-restore-….dump` 匯回去。
3. 照最後一行的提示執行 `deploy.sh <雜湊>`，它會補上備份之後才有的遷移，並啟動 API。
4. 確認網站的資料正確後，刪掉主機上的兩個 `.dump`（裡面有個人資料）。

換主機或主機全毀時：在新主機做完 [launch-checklist.md](launch-checklist.md) 的第 4、6、7、8 節（DNS 改指新主機），再照上面還原。系統管理員的身分在資料裡，不必重設；
之後要重設備份的 cron。

### 在本機演練

改了單元檔、腳本、`Caddyfile.prod` 或防火牆之後，用這個在自己電腦上走一遍。它在 Docker 裡起一台有 systemd 的 AlmaLinux，
照清單設好使用者與防火牆，拿目前的工作目錄建映像並部署上去；旁邊有代替 ghcr.io 與 R2 的容器，`cloudflare` 模式再加一個代替 Cloudflare 的。需要本機的 80 與 443 沒有人用，約 5 分鐘：

```bash
deploy/rehearsal/up.sh cloudflare
```

不經過 Cloudflare 的做法用 `direct` 取代 `cloudflare`。之後瀏覽器開 `https://buygo.localhost`（憑證是自己簽的）。進主機執行腳本：

```bash
docker exec -it buygo-rehearsal-host ssh -i /root/deploy-key deploy@localhost
```

用完移除：

```bash
deploy/rehearsal/down.sh
```

演練不到的：真的 Cloudflare、真的憑證、SELinux、實體重開機。這些在 [launch-checklist.md](launch-checklist.md) 各有確認項目。
