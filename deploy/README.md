# deploy — 本機的「與正式相同的組合」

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
- 圖片留在 volume `buygo_storage_data`。正式環境在階段 7 換成 R2，設定名稱照 A-13 的表。

## 前端開發（`ng serve`）

資料庫照上面用 compose 跑（`db` 只在 `127.0.0.1:5432` 開放給本機），API 與前端在本機跑：

```bash
cd api && cp .env.example .env    # DB_PASSWORD 與 deploy/.env 相同
go run ./cmd/migrate up && go run ./cmd/server
cd web && npm start               # http://localhost:4200，/api 與 /auth 轉到 localhost:8080
```

前端的 `apiUrl` 在所有環境都是 `/api`，所以瀏覽器永遠只對同一個來源發請求。
