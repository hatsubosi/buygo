-- BuyGo 資料表的最終形狀（PostgreSQL 19）
--
-- 用途：資料表最終形狀的說明版。api/migrations/00013_baseline.sql 是照這份合併成的唯一初始遷移檔，
-- 兩份建出來的結構相同，加上之後的遷移檔（00014 起）才等於這份。之後改資料表要新增遷移檔（不改 00013），並同步改這份。
-- 這份與 domain-rules.md、algorithms.md、frontend.md、decisions.md 加上 proto/buygo/v1/ 就是準則；規則改了，同一個提交裡改這份。
--
-- 已於 2026-12-14 對 postgres:19-alpine 實際執行成功，並用 schema-check.sh 驗證過約束、連帶刪除與併發的鎖。
-- 改了這份之後，重新跑一次 schema-check.sh。
--
-- 約定：主鍵 uuid（由程式產生，不用資料庫預設值）；時間 timestamptz；新台幣金額 bigint；
--       外幣價格 numeric(12,2)；匯率 numeric(12,6)；列舉用 text 加 CHECK。
--       使用者輸入的文字都有長度上限（OR-18）；網址最長 2,000 字（UR-01，格式由程式檢查）。

-- ───────────── 使用者與登入 ─────────────

CREATE TABLE users (
    id            uuid PRIMARY KEY,
    display_name  text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 50),
    avatar_url    text,
    email         text,                       -- 不唯一：系統不依 Email 辨識使用者
    role          text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'organizer', 'sysadmin')),
    suspended_at  timestamptz,
    default_contact_platform  text CHECK (default_contact_platform IS NULL OR default_contact_platform IN ('line', 'discord', 'plurk', 'other')),
    default_contact_handle    text CHECK (default_contact_handle IS NULL OR length(default_contact_handle) <= 100),
    created_at    timestamptz NOT NULL DEFAULT now(),
    deleted_at    timestamptz,                -- 使用者刪除自己的時間（AU-15）；這一列只留給訂單、報名、團購與活動指著
    email_confirmed_at  timestamptz,          -- 這個信箱可以寄通知的時間；NULL 是還沒確認（NT-02）
    notify_activity     boolean NOT NULL DEFAULT true,   -- 和自己的訂單、報名、經營有關的通知
    notify_deadline     boolean NOT NULL DEFAULT false,  -- 團購快截止
    unsubscribe_token   text,                 -- 信末關閉連結用；第一次寄信時產生
    CONSTRAINT users_deleted_check CHECK (deleted_at IS NULL OR
        (role = 'user' AND email IS NULL AND avatar_url IS NULL AND suspended_at IS NULL
         AND default_contact_platform IS NULL AND default_contact_handle IS NULL
         AND email_confirmed_at IS NULL AND unsubscribe_token IS NULL AND NOT notify_activity AND NOT notify_deadline))
);
CREATE INDEX users_display_name_idx ON users (lower(display_name));
CREATE UNIQUE INDEX users_unsubscribe_token_idx ON users (unsubscribe_token) WHERE unsubscribe_token IS NOT NULL;

CREATE TABLE user_identities (
    id          uuid PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider    text NOT NULL CHECK (provider IN ('discord', 'line', 'google', 'apple', 'dev')),
    subject     text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, subject),
    UNIQUE (user_id, provider)                -- 一位使用者每種登入方式最多綁一個
);

CREATE TABLE sessions (
    id            uuid PRIMARY KEY,
    token_hash    bytea NOT NULL UNIQUE,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL,          -- 沒有預設值：由程式用注入的時鐘寫入（90 天上限要和它比）
    last_seen_at  timestamptz NOT NULL,          -- 同上
    expires_at    timestamptz NOT NULL
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE access_tokens (
    id            uuid PRIMARY KEY,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    token_hash    bytea NOT NULL UNIQUE,
    expires_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    last_used_at  timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX access_tokens_user_id_idx ON access_tokens (user_id);

-- ───────────── 全站公告 ─────────────

CREATE TABLE announcements (
    id          uuid PRIMARY KEY,
    title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 100),
    body        text NOT NULL DEFAULT '' CHECK (length(body) <= 5000),
    pinned      boolean NOT NULL DEFAULT false,
    starts_at   timestamptz NOT NULL,
    ends_at     timestamptz CHECK (ends_at IS NULL OR ends_at > starts_at),
    created_by  uuid NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX announcements_window_idx ON announcements (starts_at, ends_at);

-- ───────────── 模板（全站共用） ─────────────

CREATE TABLE rate_rounding_templates (
    id               uuid PRIMARY KEY,
    name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    source_currency  text NOT NULL CHECK (source_currency ~ '^[A-Z]{3}$'),
    exchange_rate    numeric(12,6) NOT NULL CHECK (exchange_rate > 0),
    rounding_method  text NOT NULL CHECK (rounding_method IN ('floor', 'ceil', 'round')),
    rounding_digit   int  NOT NULL CHECK (rounding_digit BETWEEN 0 AND 4),
    created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE spec_templates (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    spec_names  text[] NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- ───────────── 團購 ─────────────

CREATE TABLE group_buys (
    id                         uuid PRIMARY KEY,
    creator_id                 uuid NOT NULL REFERENCES users (id),
    title                      text NOT NULL CHECK (length(title) BETWEEN 1 AND 100),
    description                text CHECK (description IS NULL OR length(description) <= 5000),
    cover_image_key            text,
    status                     text NOT NULL DEFAULT 'draft'
                               CHECK (status IN ('draft', 'open', 'closed', 'archived')),
    deadline                   timestamptz,
    source_currency            text NOT NULL CHECK (source_currency ~ '^[A-Z]{3}$'),   -- 三個大寫英文字母（ISO 4217 的寫法），可以是 TWD
    exchange_rate              numeric(12,6) NOT NULL CHECK (exchange_rate > 0),
    actual_exchange_rate       numeric(12,6) CHECK (actual_exchange_rate IS NULL OR actual_exchange_rate > 0),
    rounding_method            text NOT NULL DEFAULT 'ceil' CHECK (rounding_method IN ('floor', 'ceil', 'round')),
    rounding_digit             int  NOT NULL DEFAULT 0 CHECK (rounding_digit BETWEEN 0 AND 4),
    pricing_mode               text NOT NULL DEFAULT 'per_item' CHECK (pricing_mode IN ('per_item', 'whole_order')),
    notice_text                text CHECK (notice_text IS NULL OR length(notice_text) <= 5000),
    expected_arrival_text      text CHECK (expected_arrival_text IS NULL OR length(expected_arrival_text) <= 200),
    pickup_timing              text NOT NULL DEFAULT 'at_order' CHECK (pickup_timing IN ('at_order', 'at_arrival')),
    payment_timing             text NOT NULL DEFAULT 'at_order' CHECK (payment_timing IN ('at_order', 'at_delivery')),
    payment_timing_changed_at  timestamptz,
    payment_cash_enabled       boolean NOT NULL DEFAULT true,
    payment_transfer_enabled   boolean NOT NULL DEFAULT false,
    transfer_instructions      text CHECK (transfer_instructions IS NULL OR length(transfer_instructions) <= 1000),
    created_at                 timestamptz NOT NULL DEFAULT now(),
    updated_at                 timestamptz NOT NULL DEFAULT now(),
    archived_at                timestamptz,    -- 封存的時間；滿 90 天清掉收件資料與後五碼（GB-22）
    organizer_contacts         jsonb NOT NULL DEFAULT '[]'    -- 主辦人聯絡方式（GB-23）：{label, platform, handle} 的陣列
        CHECK (jsonb_typeof(organizer_contacts) = 'array' AND jsonb_array_length(organizer_contacts) <= 5),
    organizer_contact_visibility text NOT NULL DEFAULT 'participants'
        CHECK (organizer_contact_visibility IN ('participants', 'everyone')),
    visibility                 text NOT NULL DEFAULT 'everyone'    -- 誰看得到（GB-25）：everyone 會出現在首頁、不用登入也讀得到；signed_in 不在首頁、要登入才讀得到
        CHECK (visibility IN ('everyone', 'signed_in')),
    vip_exchange_rate          numeric(12,6) CHECK (vip_exchange_rate > 0),   -- VIP 匯率（VP-01）；NULL = 沒設
    unpaid_reminded_at         timestamptz,    -- 上次按「通知還沒付清的人」的時間（NT-19）
    discord_webhook_url        text,           -- 只寫不讀，不在任何回應裡（NT-25）
    discord_webhook_failed_at  timestamptz,    -- 上次發不出去；有值就不記也不送（NT-27）
    deadline_reminded_for      timestamptz,    -- 已經發過「快截止」的截止時間（NT-28）
    deadline_closed_posted_for timestamptz,    -- 已經發過「已截止」的截止時間（NT-28）
    proposals_open             boolean NOT NULL DEFAULT false,    -- 開放成員提出商品（PX-01）
    proposal_pending_limit     integer NOT NULL DEFAULT 20        -- 每人待審核的提出上限（PX-01）
        CONSTRAINT group_buys_proposal_pending_limit_check CHECK (proposal_pending_limit BETWEEN 1 AND 50),
    proxy_fee_kind             text NOT NULL DEFAULT 'none'      -- 代購費怎麼收（PX-24）
        CONSTRAINT group_buys_proxy_fee_kind_check CHECK (proxy_fee_kind IN ('none', 'fixed', 'percent')),
    proxy_fee_amount           bigint                             -- fixed：每件多少元
        CONSTRAINT group_buys_proxy_fee_amount_check CHECK (proxy_fee_amount BETWEEN 1 AND 1000000000),
    proxy_fee_percent          numeric(5,2)                       -- percent：依台幣金額的百分比
        CONSTRAINT group_buys_proxy_fee_percent_check CHECK (proxy_fee_percent > 0 AND proxy_fee_percent <= 100),
    CONSTRAINT group_buys_proxy_fee_check CHECK ((proxy_fee_kind = 'fixed') = (proxy_fee_amount IS NOT NULL)
        AND (proxy_fee_kind = 'percent') = (proxy_fee_percent IS NOT NULL)),
    CONSTRAINT group_buys_archived_at_check CHECK ((status = 'archived') = (archived_at IS NOT NULL))
);
CREATE INDEX group_buys_status_deadline_idx ON group_buys (status, deadline);
CREATE INDEX group_buys_creator_idx ON group_buys (creator_id);

CREATE TABLE group_buy_managers (
    group_buy_id  uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_buy_id, user_id)
);
CREATE INDEX group_buy_managers_user_idx ON group_buy_managers (user_id);

-- 常用管理員：創建者記下常合作的人，團購與活動共用（FM-01）
CREATE TABLE favorite_managers (
    owner_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner_id, user_id),
    CHECK (owner_id <> user_id)
);

-- VIP 名單（VP-07）：寫入時握著團購列 FOR UPDATE。兩種寫入不拿既有團購列的鎖：建立團購（VP-12，寫的是
-- 別人還看不到的新列）與刪除自己（A-13c，可能刪到同一瞬間才把他加進去、它沒鎖住的團購的列）
CREATE TABLE group_buy_vips (
    group_buy_id  uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_buy_id, user_id)
);
CREATE INDEX group_buy_vips_user_idx ON group_buy_vips (user_id);

-- 常用 VIP：經營者記下的人（VP-10）
CREATE TABLE favorite_vips (
    owner_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner_id, user_id),
    CHECK (owner_id <> user_id)
);

CREATE TABLE pickup_options (
    id            uuid PRIMARY KEY,
    group_buy_id  uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    type          text NOT NULL CHECK (type IN ('self', 'home', 'store')),
    fee           bigint NOT NULL DEFAULT 0 CHECK (fee >= 0),
    info_mode     text NOT NULL DEFAULT 'collect' CHECK (info_mode IN ('collect', 'external_link')),
    external_url  text CHECK (external_url IS NULL OR length(external_url) <= 2000),
    note          text CHECK (note IS NULL OR length(note) BETWEEN 1 AND 30),   -- 主辦人的備註，例如「面交（限雙北）」；純文字、公開（PK-08）
    UNIQUE (group_buy_id, type),
    CHECK (info_mode = 'collect' OR type = 'store')   -- 外部連結目前只用於店到店
);

CREATE TABLE products (
    id                  uuid PRIMARY KEY,
    group_buy_id        uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    name                text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    description         text CHECK (description IS NULL OR length(description) <= 5000),
    image_key           text,                  -- 經由上傳取得的物件鍵
    external_image_url  text CHECK (external_image_url IS NULL OR length(external_image_url) <= 2000),  -- 批次建立時 agent 給的外部圖片網址；有 image_key 時以 image_key 為準
    price_original      numeric(12,2) NOT NULL CHECK (price_original >= 0),
    exchange_rate       numeric(12,6) CHECK (exchange_rate IS NULL OR exchange_rate > 0),
    rounding_method     text CHECK (rounding_method IS NULL OR rounding_method IN ('floor', 'ceil', 'round')),
    rounding_digit      int  CHECK (rounding_digit IS NULL OR rounding_digit BETWEEN 0 AND 4),
    CHECK ((rounding_method IS NULL) = (rounding_digit IS NULL)),   -- 進位的覆寫要嘛兩個都有、要嘛都沒有
    price_final         bigint NOT NULL CHECK (price_final >= 0),
    source_url          text CHECK (source_url IS NULL OR length(source_url) <= 2000),
    sort_order          int NOT NULL DEFAULT 0,
    created_at          timestamptz NOT NULL DEFAULT now(),
    vip_price_final     bigint CHECK (vip_price_final >= 0),   -- VIP 價（VP-01）；NULL = 沒有
    proposed_by         uuid CONSTRAINT products_proposed_by_fkey REFERENCES users (id),
                                                               -- 代購商品是誰提出的（PX-18）；NULL = 上架商品
    bundle_opening      text CHECK (bundle_opening IN ('managers', 'members')),  -- 套組：誰可以開（BD-01）；NULL = 一般商品
    bundle_max          integer CHECK (bundle_max BETWEEN 1 AND 100),            -- 套組：最多幾套
    CONSTRAINT products_bundle_check CHECK ((bundle_opening IS NULL) = (bundle_max IS NULL)),
    CONSTRAINT products_bundle_listed CHECK (bundle_opening IS NULL OR proposed_by IS NULL)   -- 提出的商品不是套組（BD-03）
);
CREATE INDEX products_group_buy_idx ON products (group_buy_id, sort_order);
CREATE INDEX products_proposed_by_idx ON products (proposed_by) WHERE proposed_by IS NOT NULL;

CREATE TABLE product_specs (
    id                  uuid PRIMARY KEY,
    product_id          uuid NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    name                text NOT NULL CHECK (length(name) <= 50),
    is_default          boolean NOT NULL DEFAULT false,
    CHECK ((name = '') = is_default),          -- 預設規格（沒有變體的商品唯一的那個規格）的名稱是空字串；其他規格要有名稱（PR-01）
    max_quantity        int CHECK (max_quantity IS NULL OR max_quantity >= 0),
    per_person_limit    int CHECK (per_person_limit IS NULL OR per_person_limit > 0),
    price_original      numeric(12,2) CHECK (price_original IS NULL OR price_original >= 0),  -- 規格自己的原始價格；NULL = 沿用商品的（PR-13）
    CONSTRAINT product_specs_default_price_check CHECK (NOT (is_default AND price_original IS NOT NULL)),  -- 預設規格不自訂價格
    price_final         bigint NOT NULL CHECK (price_final >= 0),                          -- 規格實際的台幣價格（PR-13）；下單的單價取這個值
    vip_price_final     bigint CHECK (vip_price_final >= 0),                               -- 規格的 VIP 價（VP-01）；NULL = 沒有
    proxy_fee_final     bigint NOT NULL DEFAULT 0                  -- 代購商品現在的每件代購費（PX-25）；上架商品是 0
        CONSTRAINT product_specs_proxy_fee_final_check CHECK (proxy_fee_final >= 0),
    vip_proxy_fee_final bigint                                     -- VIP 價的每件代購費；NULL = 沒有 VIP 價
        CONSTRAINT product_specs_vip_proxy_fee_final_check CHECK (vip_proxy_fee_final >= 0),
    image_key           text,
    external_image_url  text CHECK (external_image_url IS NULL OR length(external_image_url) <= 2000),
    source_url          text CHECK (source_url IS NULL OR length(source_url) <= 2000),
    sort_order          int NOT NULL DEFAULT 0,
    bundle_quantity     integer CHECK (bundle_quantity BETWEEN 1 AND 1000),      -- 套組的子項目每套幾個（BD-01）；一般商品 NULL
    CONSTRAINT product_specs_bundle_check CHECK (bundle_quantity IS NULL
        OR (NOT is_default AND price_original IS NOT NULL AND max_quantity IS NULL)),
    UNIQUE (product_id, name) DEFERRABLE INITIALLY DEFERRED   -- 延後檢查：同一筆交易內互換兩個規格的名稱不會被擋
);

-- 代購的提出（PX-02～07）。proposers：one row per person who ever proposed in a group buy: how to reach them until
-- they have an order, and the row that serializes their proposals (PX-05, PX-06).
CREATE TABLE proposers (
    group_buy_id     uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id          uuid NOT NULL REFERENCES users (id),
    contact_platform text NOT NULL CHECK (contact_platform IN ('line', 'discord', 'plurk', 'other')),
    contact_handle   text NOT NULL CHECK (length(contact_handle) BETWEEN 1 AND 100),
    notice_agreed_at timestamptz,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    PRIMARY KEY (group_buy_id, user_id)
);
CREATE INDEX proposers_user_idx ON proposers (user_id);

CREATE TABLE proposals (
    id              uuid PRIMARY KEY,
    group_buy_id    uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id         uuid NOT NULL REFERENCES users (id),
    url             text CHECK (length(url) BETWEEN 1 AND 2000),          -- NULL: cleared (PX-37, PX-38)
    name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    spec_name       text NOT NULL DEFAULT '' CHECK (length(spec_name) <= 50),
    price_original  numeric(12,2) NOT NULL CHECK (price_original >= 0),
    source_currency text NOT NULL CHECK (source_currency ~ '^[A-Z]{3}$'),
    quantity        integer NOT NULL CHECK (quantity BETWEEN 1 AND 100000),
    note            text CHECK (length(note) <= 500),
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'rejected')),
    version         integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    reject_reason   text CHECK (length(reject_reason) <= 200),
    product_id      uuid REFERENCES products (id) ON DELETE SET NULL,
    decided_by      uuid REFERENCES users (id),
    decided_at      timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CONSTRAINT proposals_decided_check CHECK ((status = 'pending') = (decided_at IS NULL)
        AND (decided_at IS NULL) = (decided_by IS NULL)),
    CONSTRAINT proposals_reason_check CHECK (reject_reason IS NULL OR status = 'rejected'),
    CONSTRAINT proposals_product_check CHECK (product_id IS NULL OR status = 'accepted')
);
CREATE INDEX proposals_group_buy_idx ON proposals (group_buy_id, status, created_at, id);
CREATE INDEX proposals_member_idx ON proposals (user_id, group_buy_id);
CREATE UNIQUE INDEX proposals_product_idx ON proposals (product_id) WHERE product_id IS NOT NULL;

-- ───────────── 套組：開出來的每一套（BD-09 到 BD-14） ─────────────
-- 指向商品、不指向團購：外鍵就是一把鎖，而寫這裡的交易握著訂單的鎖。不 CASCADE：開過套組的商品不能刪（BD-06）。
CREATE TABLE bundles (
    id          uuid PRIMARY KEY,               -- 成員開的由畫面產生（BD-10）
    product_id  uuid NOT NULL REFERENCES products (id),
    number      integer NOT NULL CHECK (number > 0),   -- 第幾套：同一項商品裡最大的加 1
    owner_id    uuid NOT NULL REFERENCES users (id),   -- 主人
    self_opened boolean NOT NULL,               -- 現在的主人是自己開的（至少留 1 個，BD-20）
    created_at  timestamptz NOT NULL,
    settled_at  timestamptz,                    -- 結算的時刻；空的才能認領、取消認領
    ordered_at  timestamptz,                    -- 整套離開「未下單」的時刻
    failed_at   timestamptz,                    -- 整套失敗的時刻
    UNIQUE (product_id, number),
    UNIQUE (id, product_id),
    CHECK (ordered_at IS NULL OR settled_at IS NOT NULL)
);
CREATE INDEX bundles_unsettled ON bundles (product_id) WHERE settled_at IS NULL AND failed_at IS NULL;
CREATE INDEX bundles_owner ON bundles (owner_id);

-- ───────────── 訂單（含商品狀態的七個值與加減項） ─────────────

CREATE TABLE orders (
    id                       uuid PRIMARY KEY,
    group_buy_id             uuid NOT NULL REFERENCES group_buys (id),
    user_id                  uuid NOT NULL REFERENCES users (id),
    contact_platform         text NOT NULL CHECK (contact_platform IN ('line', 'discord', 'plurk', 'other')),
    contact_handle           text NOT NULL CHECK (length(contact_handle) BETWEEN 1 AND 100),
    note                     text CHECK (note IS NULL OR length(note) <= 500),
    pickup_type              text CHECK (pickup_type IS NULL OR pickup_type IN ('self', 'home', 'store')),
    shipping_fee             bigint NOT NULL DEFAULT 0 CHECK (shipping_fee >= 0),
    recipient_name           text CHECK (recipient_name IS NULL OR length(recipient_name) <= 50),
    recipient_phone          text CHECK (recipient_phone IS NULL OR length(recipient_phone) <= 50),
    address                  text CHECK (address IS NULL OR length(address) <= 200),
    store_brand              text CHECK (store_brand IS NULL OR length(store_brand) <= 50),
    store_name               text CHECK (store_name IS NULL OR length(store_name) <= 50),
    pickup_external_url      text CHECK (pickup_external_url IS NULL OR length(pickup_external_url) <= 2000),
    pickup_external_done_at  timestamptz,
    notice_agreed_at         timestamptz,
    created_at               timestamptz NOT NULL,   -- 沒有預設值：由程式用時鐘寫入（A-18 的 payment_timing_changed 要和它比）
    updated_at               timestamptz NOT NULL DEFAULT now(),
    pickup_code              text NOT NULL UNIQUE CHECK (length(pickup_code) >= 22),   -- 取貨碼，建立時產生、不變（QR-03）
    UNIQUE (group_buy_id, user_id)
);
CREATE INDEX orders_user_idx ON orders (user_id);

CREATE TABLE order_items (
    id          uuid PRIMARY KEY,
    order_id    uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id  uuid NOT NULL REFERENCES products (id),       -- 不 CASCADE：有明細的商品不能刪
    spec_id     uuid NOT NULL REFERENCES product_specs (id),  -- 同上
    quantity    int NOT NULL CHECK (quantity > 0),
    unit_price  bigint CHECK (unit_price IS NULL OR unit_price >= 0),
    unit_fee    bigint NOT NULL DEFAULT 0      -- 定住的每件代購費（PX-25）；整單結算的明細一律是 0
                CONSTRAINT order_items_unit_fee_check CHECK (unit_fee >= 0),
    status      text NOT NULL DEFAULT 'unordered'
                CHECK (status IN ('unordered', 'ordered', 'arrived_overseas', 'shipped_overseas',
                                  'arrived_domestic', 'delivered', 'failed')),
    ordered_at  timestamptz NOT NULL,          -- 沒有預設值：由程式用時鐘寫入（OR-04、分配的先後）；拆明細時沿用原值
    bundle_id       uuid,                      -- 套組的子項目：哪一套；一般明細 NULL
    bundle_fallback boolean NOT NULL DEFAULT false,  -- 沒人認領、歸給主人的
    CONSTRAINT order_items_bundle_fkey FOREIGN KEY (bundle_id, product_id) REFERENCES bundles (id, product_id),
    CONSTRAINT order_items_fallback_check CHECK (NOT bundle_fallback OR bundle_id IS NOT NULL)
);
CREATE INDEX order_items_order_idx ON order_items (order_id);
CREATE INDEX order_items_bundle ON order_items (bundle_id) WHERE bundle_id IS NOT NULL;
CREATE INDEX order_items_spec_status_idx ON order_items (spec_id, status, ordered_at, id);

CREATE TABLE order_adjustments (
    id          uuid PRIMARY KEY,
    order_id    uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    label       text NOT NULL CHECK (length(label) BETWEEN 1 AND 100),
    amount      bigint NOT NULL CHECK (amount <> 0),
    created_by  uuid NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX order_adjustments_order_idx ON order_adjustments (order_id);

-- 追蹤號碼（TN-01 到 TN-03）：海外寄出的只填 group_buy_id，屬於團購；國內寄出的只填 order_id，屬於那張訂單，不指向團購列（A-19）。長度算字元，與程式一致。
CREATE TABLE tracking_numbers (
    id           uuid PRIMARY KEY,
    group_buy_id uuid REFERENCES group_buys (id) ON DELETE CASCADE,
    order_id     uuid REFERENCES orders (id) ON DELETE CASCADE,
    number       text NOT NULL CHECK (length(number) BETWEEN 1 AND 40),
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 30),
    created_by   uuid NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(group_buy_id, order_id) = 1)
);
CREATE INDEX tracking_numbers_order_idx ON tracking_numbers (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX tracking_numbers_group_buy_idx ON tracking_numbers (group_buy_id) WHERE group_buy_id IS NOT NULL;

-- ───────────── 費用與分攤 ─────────────

CREATE TABLE group_buy_costs (
    id                  uuid PRIMARY KEY,
    group_buy_id        uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    kind                text NOT NULL CHECK (kind IN ('overseas_shipping', 'international_shipping', 'customs', 'other')),
    name                text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    amount              numeric(12,2) NOT NULL CHECK (amount > 0),
    currency            text NOT NULL,       -- 'TWD' 或該團購的來源幣別（由程式檢查）
    shared              boolean NOT NULL DEFAULT false,
    split_method        text NOT NULL DEFAULT 'by_amount' CHECK (split_method IN ('by_amount', 'per_head', 'by_quantity')),
    share_confirmed_at  timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (share_confirmed_at IS NULL OR shared)
);
CREATE INDEX group_buy_costs_group_buy_idx ON group_buy_costs (group_buy_id);

CREATE TABLE cost_shares (
    cost_id   uuid NOT NULL REFERENCES group_buy_costs (id) ON DELETE CASCADE,
    order_id  uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    amount    bigint NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (cost_id, order_id)
);
CREATE INDEX cost_shares_order_idx ON cost_shares (order_id);

-- ───────────── 活動報名 ─────────────

CREATE TABLE events (
    id                        uuid PRIMARY KEY,
    creator_id                uuid NOT NULL REFERENCES users (id),
    title                     text NOT NULL CHECK (length(title) BETWEEN 1 AND 100),
    description               text CHECK (description IS NULL OR length(description) <= 5000),
    cover_image_key           text,
    status                    text NOT NULL DEFAULT 'draft'
                              CHECK (status IN ('draft', 'open', 'closed', 'archived')),
    start_time                timestamptz NOT NULL,
    end_time                  timestamptz NOT NULL,
    location                  text NOT NULL DEFAULT '' CHECK (length(location) <= 200),
    registration_deadline     timestamptz,
    allow_modification        boolean NOT NULL DEFAULT true,
    notice_text               text CHECK (notice_text IS NULL OR length(notice_text) <= 5000),
    payment_cash_enabled      boolean NOT NULL DEFAULT true,
    payment_transfer_enabled  boolean NOT NULL DEFAULT false,
    transfer_instructions     text CHECK (transfer_instructions IS NULL OR length(transfer_instructions) <= 1000),
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    archived_at               timestamptz,    -- 封存的時間；滿 90 天清掉後五碼（EV-04）
    organizer_contacts        jsonb NOT NULL DEFAULT '[]'     -- 主辦人聯絡方式（EV-05），比照 group_buys
        CHECK (jsonb_typeof(organizer_contacts) = 'array' AND jsonb_array_length(organizer_contacts) <= 5),
    organizer_contact_visibility text NOT NULL DEFAULT 'participants'
        CHECK (organizer_contact_visibility IN ('participants', 'everyone')),
    visibility                text NOT NULL DEFAULT 'everyone'    -- 誰看得到（EV-07），比照 group_buys
        CHECK (visibility IN ('everyone', 'signed_in')),
    time_zone                 text NOT NULL DEFAULT 'Asia/Taipei' CHECK (time_zone <> ''),  -- IANA 名稱，開始與結束時間照它顯示（EV-06）；名稱由後端驗證
    unpaid_reminded_at        timestamptz,     -- 上次按「通知還沒付清的人」的時間（NT-19）
    discord_webhook_url       text,            -- 只寫不讀，不在任何回應裡（NT-25）
    discord_webhook_failed_at timestamptz,     -- 上次發不出去；有值就不記也不送（NT-27）
    deadline_reminded_for     timestamptz,     -- 已經發過「快截止」的截止時間（NT-28）
    deadline_closed_posted_for timestamptz,    -- 已經發過「已截止」的截止時間（NT-28）
    CHECK (end_time >= start_time),
    CONSTRAINT events_archived_at_check CHECK ((status = 'archived') = (archived_at IS NOT NULL))
);
CREATE INDEX events_status_deadline_idx ON events (status, registration_deadline);
CREATE INDEX events_creator_idx ON events (creator_id);

CREATE TABLE event_managers (
    event_id    uuid NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, user_id)
);
CREATE INDEX event_managers_user_idx ON event_managers (user_id);

CREATE TABLE event_items (
    id                uuid PRIMARY KEY,
    event_id          uuid NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    name              text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    price             bigint NOT NULL CHECK (price >= 0),
    start_time        timestamptz,
    end_time          timestamptz,
    min_participants  int CHECK (min_participants IS NULL OR min_participants > 0),
    max_participants  int CHECK (max_participants IS NULL OR max_participants >= 0),
    allow_multiple    boolean NOT NULL DEFAULT false,
    sort_order        int NOT NULL DEFAULT 0
);
CREATE INDEX event_items_event_idx ON event_items (event_id, sort_order);

CREATE TABLE event_discounts (
    id                  uuid PRIMARY KEY,
    event_id            uuid NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    min_distinct_items  int NOT NULL CHECK (min_distinct_items >= 2),
    discount_amount     bigint NOT NULL CHECK (discount_amount > 0),
    UNIQUE (event_id, min_distinct_items)
);

CREATE TABLE registrations (
    id                uuid PRIMARY KEY,
    event_id          uuid NOT NULL REFERENCES events (id),
    user_id           uuid REFERENCES users (id),   -- 空值＝現場報名（沒有帳號的人，RG-21）
    walk_in_name      text CHECK (length(walk_in_name) <= 50),   -- 現場報名打上去的名字；'' 是清掉了（A-13b）
    contact_platform  text CHECK (contact_platform IN ('line', 'discord', 'plurk', 'other')),
    contact_handle    text CHECK (length(contact_handle) BETWEEN 1 AND 100),
    note              text CHECK (note IS NULL OR length(note) <= 500),
    discount_amount   bigint NOT NULL DEFAULT 0 CHECK (discount_amount >= 0),   -- 多項目優惠；每次儲存報名時依當下的規則重算（RG-06）
    notice_agreed_at  timestamptz,
    checkin_code      text NOT NULL UNIQUE CHECK (length(checkin_code) >= 22),   -- 報到碼，建立時產生、不變（QR-01）
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (event_id, user_id),   -- 空值互不相同：一個活動可以有很多筆現場報名
    CONSTRAINT registrations_walk_in_check CHECK ((user_id IS NULL) = (walk_in_name IS NOT NULL)),
    CONSTRAINT registrations_walk_in_platform_check CHECK ((user_id IS NULL) = (contact_platform IS NULL)),
    CONSTRAINT registrations_walk_in_handle_check CHECK ((user_id IS NULL) = (contact_handle IS NULL))
);
CREATE INDEX registrations_user_idx ON registrations (user_id);

CREATE TABLE registration_items (
    registration_id  uuid NOT NULL REFERENCES registrations (id) ON DELETE CASCADE,
    event_item_id    uuid NOT NULL REFERENCES event_items (id),   -- 不 CASCADE：有人報名的項目不能刪
    quantity         int NOT NULL CHECK (quantity > 0),
    unit_price       bigint NOT NULL CHECK (unit_price >= 0),
    attended_quantity int NOT NULL DEFAULT 0,      -- 已到名額數（AT-01）
    attended_at      timestamptz,                  -- 最後一次登記出席的時間
    attended_by      uuid REFERENCES users (id),   -- 最後一次登記的人
    PRIMARY KEY (registration_id, event_item_id),
    CHECK (attended_quantity >= 0 AND attended_quantity <= quantity)
);
CREATE INDEX registration_items_item_idx ON registration_items (event_item_id);

-- ───────────── 付款紀錄（訂單與報名共用） ─────────────

CREATE TABLE payments (
    id               uuid PRIMARY KEY,
    order_id         uuid REFERENCES orders (id) ON DELETE CASCADE,
    registration_id  uuid REFERENCES registrations (id) ON DELETE CASCADE,
    method           text NOT NULL CHECK (method IN ('cash', 'transfer')),
    account_last5    text CHECK (account_last5 IS NULL OR account_last5 ~ '^[0-9]{5}$'),
    amount           bigint NOT NULL CHECK (amount <> 0),   -- 負數只允許管理員代記的退款，由程式檢查
    paid_at          timestamptz NOT NULL,
    status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed', 'rejected')),
    reject_reason    text CHECK (reject_reason IS NULL OR length(reject_reason) <= 200),
    confirmed_at     timestamptz,
    confirmed_by     uuid REFERENCES users (id),
    recorded_by      uuid NOT NULL REFERENCES users (id),   -- 誰建立這筆：成員自己，或代記的管理員
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ((order_id IS NULL) <> (registration_id IS NULL))
);
CREATE INDEX payments_order_idx ON payments (order_id);
CREATE INDEX payments_registration_idx ON payments (registration_id);

-- ───────────── 管理員邀請（團購與活動共用） ─────────────

CREATE TABLE manager_invites (
    id            uuid PRIMARY KEY,
    token_hash    bytea NOT NULL UNIQUE,
    group_buy_id  uuid REFERENCES group_buys (id) ON DELETE CASCADE,
    event_id      uuid REFERENCES events (id) ON DELETE CASCADE,
    created_by    uuid NOT NULL REFERENCES users (id),
    expires_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    used_at       timestamptz,                    -- 一個邀請只能用一次（GB-07）
    used_by       uuid REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((group_buy_id IS NULL) <> (event_id IS NULL)),
    CHECK ((used_at IS NULL) = (used_by IS NULL))
);

-- ───────────── 通知（A-20） ─────────────

-- 等本人點確認連結的信箱，一人一列；只在握著那個人的 users 列時寫入。
CREATE TABLE email_changes (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    email      text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
    token      text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL,            -- 最後一次要確認信的時間
    expires_at timestamptz NOT NULL
);

-- 每寄一封先記一列（連線之前寫；沒把信的內容交出去就結束的話刪掉），給每日額度與確認信的上限用；不指向任何人，48 小時後清掉。
CREATE TABLE mail_sends (
    id           uuid PRIMARY KEY,
    sent_at      timestamptz NOT NULL,
    class        text NOT NULL CHECK (class IN ('confirm', 'activity', 'deadline')),
    address_hash bytea NOT NULL,                -- 小寫、去掉 +後綴的地址的 SHA-256
    requester_hashes bytea[],                   -- 只有確認信：要求的人當時每個登入方式 provider:subject 與本人 ID 的 SHA-256
    CONSTRAINT mail_sends_requester_check CHECK (requester_hashes IS NULL OR class = 'confirm')
);
CREATE INDEX mail_sends_sent_at_idx ON mail_sends (sent_at);
CREATE INDEX mail_sends_address_idx ON mail_sends (address_hash, sent_at);

-- 寄件匣。沒有任何外鍵：外鍵就是一把鎖，而寫這裡的交易可能只握著訂單的鎖。
CREATE TABLE notifications (
    id         uuid PRIMARY KEY,
    kind       text NOT NULL CHECK (kind IN ('confirm_email', 'amount_due', 'amount_due_reminder', 'arrived',
                   'store_link', 'payment_confirmed', 'payment_rejected', 'payment_reported', 'manager_added',
                   'made_creator', 'deadline_soon', 'discord_opened', 'discord_deadline_soon', 'discord_closed',
                   'discord_arrived', 'proposal_accepted', 'proposal_rejected',
                   'bundle_settled', 'bundle_owner')),
    user_id    uuid,                            -- Discord 頻道訊息沒有收件人
    context_id uuid NOT NULL,                   -- 一封信講的那件事
    subject_id uuid NOT NULL,
    created_at timestamptz NOT NULL,
    not_before timestamptz NOT NULL,
    claimed_at timestamptz,                     -- 有值之後不清回 NULL
    done_at    timestamptz,
    outcome    text CHECK (outcome IN ('sent', 'skipped', 'gave_up')),
    attempts   integer NOT NULL DEFAULT 0,
    deferrals  integer NOT NULL DEFAULT 0,      -- 4xx 被要求稍後再試的次數
    CHECK ((done_at IS NULL) = (outcome IS NULL))
);
CREATE UNIQUE INDEX notifications_pending_idx ON notifications (kind, subject_id, user_id) NULLS NOT DISTINCT
    WHERE claimed_at IS NULL AND done_at IS NULL;
CREATE INDEX notifications_due_idx ON notifications (not_before) WHERE done_at IS NULL;
CREATE INDEX notifications_user_idx ON notifications (user_id);
CREATE INDEX notifications_subject_idx ON notifications (kind, subject_id, created_at);

-- 上傳封面的 JPEG 副本，給連結預覽用（PV-07）。file_id 是封面物件鍵裡的檔案 uuid。型別一定要是 uuid：
-- prune-images 把每個文字欄位裡的 uuid 都當成在用那張圖（UP-05）。沒有外鍵。
CREATE TABLE image_previews (
    file_id    uuid PRIMARY KEY,
    width      integer NOT NULL CHECK (width BETWEEN 1 AND 1200),
    height     integer NOT NULL CHECK (height BETWEEN 1 AND 1200),
    created_at timestamptz NOT NULL
);

-- 實作上需要、另外加的欄位（決定記在 decisions.md）：
--   users 的 default_contact_platform / default_contact_handle（預設的聯絡方式）
--   user_identities 的 UNIQUE (user_id, provider) 與 provider 的 'dev'（開發用假登入）
--   products / product_specs 的 external_image_url
--   payments.recorded_by
--   registrations.discount_amount（折扣在儲存報名時定住）
--   manager_invites 的 used_at / used_by（邀請只能用一次）
--   favorite_managers（常用管理員）
--   registrations.checkin_code 與 registration_items 的 attended_*（報到碼與出席紀錄）
--   各文字欄位的長度上限
--   各表的 created_at 與索引
