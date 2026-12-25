#!/bin/bash
# 對 PostgreSQL 19 驗證 schema.sql：約束、連帶刪除、「沒有就建立」的寫法、數量上限在同時下單時的鎖。
# 用法（需要 Docker）：在這個資料夾執行  bash schema-check.sh
# 它會啟動一個用完即丟的容器 buygo-schema-test，跑完後刪除。
# 2026-11-15 的結果：全部符合預期（十人同時搶上限 1 的規格，三輪都是恰好一人成功）。
# 2026-11-16 補上：預設規格的名稱（空字串）、來源幣別的格式、沒有預設值的時間欄位；重跑全部符合預期。
# 2026-11-16 再補：取貨方式的備註（最長 30 字）。
# 2026-12-14：規格補上 price_final（PR-13 之後必填，之前漏改）；對 PostgreSQL 19 重跑，全部符合預期。
# 2026-12-22：加上追蹤號碼（TN）的長度檢查、「恰好一個擁有者」與連帶刪除。
# 2026-12-22：加上取貨碼（QR-03）：每一句寫入訂單的 SQL 都要給。
# 2026-12-22：加上現場報名（RG-21）的檢查。
# 這支腳本永遠以 0 結束：要讀輸出。`ERROR` 只能出現在 `ok … -> ERROR` 的行，或標題寫明會出錯的那一段；
# 別處出現 `ERROR`（例如某一句 SQL 寫壞了，後面的檢查就沒跑到）就是這支腳本或 schema.sql 有錯。
cd "$(dirname "$0")" || exit 1
docker rm -f buygo-schema-test >/dev/null 2>&1
docker run -d --name buygo-schema-test -e POSTGRES_PASSWORD=test postgres:19-alpine >/dev/null || exit 1
for i in $(seq 1 30); do docker exec buygo-schema-test pg_isready -U postgres >/dev/null 2>&1 && break; sleep 1; done; sleep 2
docker exec -i buygo-schema-test psql -U postgres -v ON_ERROR_STOP=1 -q < schema.sql || { echo "schema.sql 執行失敗"; exit 1; }
echo "schema.sql 執行成功"
trap 'docker rm -f buygo-schema-test >/dev/null 2>&1' EXIT
P() { docker exec -i buygo-schema-test psql -U postgres -q -At "$@"; }
GB=00000000-0000-0000-0000-0000000000a1; PR=00000000-0000-0000-0000-0000000000b1
SA=00000000-0000-0000-0000-0000000000c1; SB=00000000-0000-0000-0000-0000000000c2
P -v ON_ERROR_STOP=1 <<SQL
insert into users(id,display_name) select gen_random_uuid(), 'u'||g from generate_series(1,12) g;
insert into group_buys(id,creator_id,title,source_currency,exchange_rate) select '$GB',(select id from users limit 1),'t','JPY',0.26;
insert into products(id,group_buy_id,name,price_original,price_final) values('$PR','$GB','p',1458,380);
insert into product_specs(id,product_id,name,is_default,max_quantity,price_final) values('$SA','$PR','A',false,1,380),('$SB','$PR','B',false,null,380);
SQL
echo "seed exit=$?"
echo "--- constraint checks (each should print ERROR)"
expect_err() { out=$(P -c "$2" 2>&1 | grep -o "ERROR.*" | cut -c1-120); if [ -z "$out" ]; then echo "!! NO ERROR for: $1"; else echo "ok  $1 -> $out"; fi; }
expect_err "deleted user keeps a switch on" "insert into users(id,display_name,deleted_at) values(gen_random_uuid(),'gone',now())"
expect_err "notification kind unknown" "insert into notifications(id,kind,context_id,subject_id,created_at,not_before) values(gen_random_uuid(),'x',gen_random_uuid(),gen_random_uuid(),now(),now())"
P -c "insert into notifications(id,kind,context_id,subject_id,created_at,not_before) select gen_random_uuid(),k,gen_random_uuid(),gen_random_uuid(),now(),now() from unnest(array['proposal_accepted','proposal_rejected','bundle_settled','bundle_owner']) k"
expect_err "finished notification without outcome" "insert into notifications(id,kind,context_id,subject_id,created_at,not_before,done_at) values(gen_random_uuid(),'arrived',gen_random_uuid(),gen_random_uuid(),now(),now(),now())"
expect_err "second unclaimed row without recipient" "insert into notifications(id,kind,context_id,subject_id,created_at,not_before) select gen_random_uuid(),'arrived','$GB','$GB',now(),now() from generate_series(1,2)"
expect_err "mail class unknown" "insert into mail_sends values(gen_random_uuid(),now(),'x','a')"
expect_err "requester on a letter that is no confirmation" "insert into mail_sends values(gen_random_uuid(),now(),'activity','a',array['r'::bytea])"
expect_err "second pending address for one user" "insert into email_changes(user_id,email,token,created_at,expires_at) select (select id from users limit 1),'a@example.com','t'||g,now(),now() from generate_series(1,2) g"
expect_err "duplicate confirmation token" "insert into email_changes(user_id,email,token,created_at,expires_at) select id,'a@example.com','same',now(),now() from users limit 2"
expect_err "VIP rate zero" "update group_buys set vip_exchange_rate = 0 where id = '$GB'"
expect_err "pending proposal limit 0" "update group_buys set proposal_pending_limit = 0 where id = '$GB'"
expect_err "pending proposal limit 51" "update group_buys set proposal_pending_limit = 51 where id = '$GB'"
expect_err "proxy fee percent without a percent" "update group_buys set proxy_fee_kind = 'percent' where id = '$GB'"
expect_err "proxy fee amount without the fixed kind" "update group_buys set proxy_fee_amount = 1 where id = '$GB'"
expect_err "proxy fee percent above 100" "update group_buys set proxy_fee_kind = 'percent', proxy_fee_percent = 100.01 where id = '$GB'"
expect_err "proxy fee amount zero" "update group_buys set proxy_fee_kind = 'fixed', proxy_fee_amount = 0 where id = '$GB'"
expect_err "negative proxy fee of a spec" "update product_specs set proxy_fee_final = -1 where id = '$SA'"
expect_err "negative VIP proxy fee" "update product_specs set vip_proxy_fee_final = -1 where id = '$SA'"
expect_err "bundle product without a maximum" "update products set bundle_opening = 'members' where id = '$PR'"
expect_err "proposed product as a bundle" "update products set bundle_opening = 'members', bundle_max = 1, proposed_by = (select id from users limit 1) where id = '$PR'"
expect_err "default spec with a count per bundle" "insert into products(id,group_buy_id,name,price_original,price_final) values('00000000-0000-0000-0000-0000000000b9','$GB','p9',100,26); insert into product_specs(id,product_id,name,is_default,bundle_quantity,price_final) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000b9','',true,1,26)"
B1=00000000-0000-0000-0000-0000000000ba
P -v ON_ERROR_STOP=1 -c "insert into products(id,group_buy_id,name,price_original,price_final,bundle_opening,bundle_max) values('$B1','$GB','box',100,26,'members',2); insert into bundles(id,product_id,number,owner_id,self_opened,created_at) select '00000000-0000-0000-0000-0000000000bb','$B1',1,id,true,now() from users limit 1; insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) select '00000000-0000-0000-0000-0000000000bc','$GB',id,'line','h','bundle-check-pickup-code',now() from users limit 1"
expect_err "second bundle with the same number" "insert into bundles(id,product_id,number,owner_id,self_opened,created_at) select gen_random_uuid(),'$B1',1,id,true,now() from users limit 1"
expect_err "line in a bundle of another product" "insert into order_items(id,order_id,product_id,spec_id,quantity,ordered_at,bundle_id) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000bc','$PR','$SB',1,now(),'00000000-0000-0000-0000-0000000000bb')"
expect_err "fallen line in no bundle" "insert into order_items(id,order_id,product_id,spec_id,quantity,ordered_at,bundle_fallback) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000bc','$PR','$SB',1,now(),true)"
P -c "delete from orders where id='00000000-0000-0000-0000-0000000000bc'; delete from bundles; delete from products where id='$B1'"
P -v ON_ERROR_STOP=1 -c "insert into image_previews values(gen_random_uuid(),1200,1,now())"
expect_err "preview copy wider than 1200" "insert into image_previews values(gen_random_uuid(),1201,1,now())"
expect_err "preview copy of no height" "insert into image_previews values(gen_random_uuid(),1,0,now())"
expect_err "product proposed by nobody we know" "update products set proposed_by = gen_random_uuid() where id = '$PR'"
expect_err "proposer with an unknown platform" "insert into proposers(group_buy_id,user_id,contact_platform,contact_handle,created_at,updated_at) select '$GB',id,'fax','h',now(),now() from users limit 1"
expect_err "pending proposal with a decision time" "insert into proposals(id,group_buy_id,user_id,name,price_original,source_currency,quantity,decided_at,created_at,updated_at) select gen_random_uuid(),'$GB',id,'n',1,'JPY',1,now(),now(),now() from users limit 1"
expect_err "pending proposal with a reason" "insert into proposals(id,group_buy_id,user_id,name,price_original,source_currency,quantity,reject_reason,created_at,updated_at) select gen_random_uuid(),'$GB',id,'n',1,'JPY',1,'no',now(),now() from users limit 1"
expect_err "proposal quantity zero" "insert into proposals(id,group_buy_id,user_id,name,price_original,source_currency,quantity,created_at,updated_at) select gen_random_uuid(),'$GB',id,'n',1,'JPY',0,now(),now() from users limit 1"
expect_err "negative VIP price" "update product_specs set vip_price_final = -1 where id = '$SA'"
expect_err "favourite VIP of oneself" "insert into favorite_vips(owner_id,user_id) select id,id from users limit 1"
expect_err "rounding override half-set" "insert into products(id,group_buy_id,name,price_original,price_final,rounding_method) values(gen_random_uuid(),'$GB','x',1,1,'ceil')"
expect_err "payment without order or registration" "insert into payments(id,method,amount,paid_at,recorded_by) values(gen_random_uuid(),'cash',100,now(),(select id from users limit 1))"
expect_err "order item quantity 0" "insert into order_items(id,order_id,product_id,spec_id,quantity,ordered_at) values(gen_random_uuid(),gen_random_uuid(),'$PR','$SA',0,now())"
expect_err "share confirmed but not shared" "insert into group_buy_costs(id,group_buy_id,kind,name,amount,currency,shared,share_confirmed_at) values(gen_random_uuid(),'$GB','customs','c',10,'TWD',false,now())"
expect_err "pickup note longer than 30" "insert into pickup_options(id,group_buy_id,type,note) values(gen_random_uuid(),'$GB','self',repeat('字',31))"
expect_err "external link on home delivery" "insert into pickup_options(id,group_buy_id,type,info_mode) values(gen_random_uuid(),'$GB','home','external_link')"
expect_err "bad item status" "insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) values('00000000-0000-0000-0000-0000000000e1','$GB',(select id from users limit 1),'line','h',gen_random_uuid()::text,now()); insert into order_items(id,order_id,product_id,spec_id,quantity,status,ordered_at) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000e1','$PR','$SB',1,'ready_for_pickup',now())"
expect_err "default spec with a name" "insert into product_specs(id,product_id,name,is_default,price_final) values(gen_random_uuid(),'$PR','X',true,380)"
expect_err "non-default spec with empty name" "insert into product_specs(id,product_id,name,is_default,price_final) values(gen_random_uuid(),'$PR','',false,380)"
expect_err "lowercase source currency" "insert into group_buys(id,creator_id,title,source_currency,exchange_rate) values(gen_random_uuid(),(select id from users limit 1),'t','jpy',0.26)"
expect_err "unknown visibility of a group buy" "update group_buys set visibility = 'nobody' where id = '$GB'"
expect_err "unknown visibility of an event" "insert into events(id,creator_id,title,start_time,end_time,visibility) values(gen_random_uuid(),(select id from users limit 1),'t',now(),now(),'friends')"
expect_err "order without created_at (no default)" "insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code) values(gen_random_uuid(),'$GB',(select id from users limit 1),'line','h',gen_random_uuid()::text)"
expect_err "session without created_at (no default)" "insert into sessions(id,token_hash,user_id,expires_at) values(gen_random_uuid(),'\\x01',(select id from users limit 1),now())"
expect_err "order without a pickup code (no default)" "insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,created_at) values(gen_random_uuid(),'$GB',(select id from users limit 1),'line','h',now())"
expect_err "pickup code shorter than 22" "insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) values(gen_random_uuid(),'$GB',(select id from users limit 1),'line','h',repeat('a',21),now())"
expect_err "tracking number empty" "insert into tracking_numbers(id,group_buy_id,number,created_by) values(gen_random_uuid(),'$GB','',(select id from users limit 1))"
expect_err "tracking number longer than 40" "insert into tracking_numbers(id,group_buy_id,number,created_by) values(gen_random_uuid(),'$GB',repeat('號',41),(select id from users limit 1))"
expect_err "tracking number without an owner" "insert into tracking_numbers(id,number,created_by) values(gen_random_uuid(),'x',(select id from users limit 1))"
EV=00000000-0000-0000-0000-0000000000e9
P -v ON_ERROR_STOP=1 -c "insert into events(id,creator_id,title,start_time,end_time) values('$EV',(select id from users limit 1),'e',now(),now())"
walkin() { echo "insert into registrations(id,event_id,user_id,walk_in_name,contact_platform,contact_handle,checkin_code) values(gen_random_uuid(),'$EV',$1,$2,$3,$4,gen_random_uuid()::text)"; }
expect_err "registration with neither user nor walk-in name" "$(walkin null null null null)"
expect_err "walk-in with a user" "$(walkin '(select id from users limit 1)' "'x'" "'line'" "'h'")"
expect_err "walk-in with a contact" "$(walkin null "'x'" "'line'" "'h'")"
expect_err "member without a contact" "$(walkin '(select id from users limit 1)' null null null)"
expect_err "walk-in name longer than 50" "$(walkin null "repeat('字',51)" null null)"
echo "--- two walk-ins of one name in one event: expect 2"
P -c "$(walkin null "'同名'" null null); $(walkin null "'同名'" null null); select count(*) from registrations where event_id='$EV'"
P -c "delete from registrations where event_id='$EV'; delete from events where id='$EV'"
expect_err "tracking number with two owners" "insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) values('00000000-0000-0000-0000-0000000000e2','$GB',(select id from users limit 1),'line','h',gen_random_uuid()::text,now()); insert into tracking_numbers(id,group_buy_id,order_id,number,created_by) values(gen_random_uuid(),'$GB','00000000-0000-0000-0000-0000000000e2','x',(select id from users limit 1))"
expect_err "tracking note longer than 30" "insert into tracking_numbers(id,group_buy_id,number,note,created_by) values(gen_random_uuid(),'$GB','x',repeat('註',31),(select id from users limit 1))"
P -c "delete from orders"
echo "--- default spec: a product without variants has one spec named '' (should succeed)"
P -v ON_ERROR_STOP=1 -c "insert into products(id,group_buy_id,name,price_original,price_final) values('00000000-0000-0000-0000-0000000000b2','$GB','p2',100,26); insert into product_specs(id,product_id,name,is_default,max_quantity,price_final) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000b2','',true,5,26); insert into group_buys(id,creator_id,title,source_currency,exchange_rate) values(gen_random_uuid(),(select id from users limit 1),'twd','TWD',1);"; echo "default spec + TWD exit=$?"
P -v ON_ERROR_STOP=1 -c "insert into pickup_options(id,group_buy_id,type,note) values(gen_random_uuid(),'$GB','self',repeat('字',30)); delete from pickup_options;"; echo "pickup note of 30 chars exit=$?"
echo "--- deferred unique: swap spec names in one transaction"
P -v ON_ERROR_STOP=1 -c "begin; update product_specs set name='B' where id='$SA'; update product_specs set name='A' where id='$SB'; commit;" ; echo "swap exit=$?"
echo "--- concurrency: cap 1, 10 users at once"
cat > /tmp/order.sql <<SQL
\set ON_ERROR_STOP 1
begin;
select 1 as x from product_specs where id='$SA' for update \gset
insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) values(gen_random_uuid(),'$GB',:'uid','line','h',gen_random_uuid()::text,now()) on conflict (group_buy_id,user_id) do nothing;
select id as oid from orders where group_buy_id='$GB' and user_id=:'uid' for update \gset
select pg_sleep(0.05) as s \gset
select (coalesce(sum(quantity),0) + 1 <= 1) as ok from order_items where spec_id='$SA' and status<>'failed' \gset
\if :ok
insert into order_items(id,order_id,product_id,spec_id,quantity,unit_price,ordered_at) values(gen_random_uuid(),:'oid','$PR','$SA',1,380,now());
commit;
\echo WON
\else
rollback;
\echo FULL
\endif
SQL
docker cp /tmp/order.sql buygo-schema-test:/tmp/order.sql >/dev/null
for round in 1 2 3; do
  P -c "delete from orders"
  for u in $(P -c "select id from users order by id limit 10"); do (docker exec buygo-schema-test psql -U postgres -q -At -v uid=$u -f /tmp/order.sql 2>&1 | grep -E "WON|FULL|ERROR") & done | sort | uniq -c | tr '\n' ' '; wait
  P -c "select ' | round $round: quantity in spec =', coalesce(sum(quantity),0) from order_items where spec_id='$SA'"
done
echo "--- same user 5 times concurrently: expect exactly 1 order, no errors"
P -c "delete from orders"; U=$(P -c "select id from users order by id desc limit 1")
for i in 1 2 3 4 5; do (docker exec buygo-schema-test psql -U postgres -q -At -c "begin; insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) values(gen_random_uuid(),'$GB','$U','line','h',gen_random_uuid()::text,now()) on conflict (group_buy_id,user_id) do nothing; select pg_sleep(0.1); select id from orders where user_id='$U' for update; commit;" 2>&1 | grep -c ERROR) & done | sort | uniq -c | tr '\n' ' '; wait
P -c "select ' | orders for that user:', count(*) from orders where user_id='$U'"
echo "--- naive INSERT then re-read after unique violation (the approach the review rejected)"
P -c "begin; insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) values(gen_random_uuid(),'$GB','$U','line','h',gen_random_uuid()::text,now()); select count(*) from orders; commit;" 2>&1 | grep -o "ERROR.*" | cut -c1-110
echo "--- status guard: delete an item that was advanced meanwhile affects 0 rows"
P -c "delete from orders; insert into orders(id,group_buy_id,user_id,contact_platform,contact_handle,pickup_code,created_at) values('00000000-0000-0000-0000-0000000000d1','$GB','$U','line','h',gen_random_uuid()::text,now()); insert into order_items(id,order_id,product_id,spec_id,quantity,ordered_at) values('00000000-0000-0000-0000-0000000000f1','00000000-0000-0000-0000-0000000000d1','$PR','$SB',2,now()); update order_items set status='ordered' where id='00000000-0000-0000-0000-0000000000f1';"
expect_err "negative unit fee" "update order_items set unit_fee = -1 where id='00000000-0000-0000-0000-0000000000f1'"
P -c "with d as (delete from order_items where id='00000000-0000-0000-0000-0000000000f1' and status='unordered' returning 1) select 'rows deleted:', count(*) from d"
echo "--- delete spec / group buy that has items (should ERROR)"
expect_err "delete referenced spec" "delete from product_specs where id='$SB'"
expect_err "delete group buy with orders" "delete from group_buys where id='$GB'"
echo "--- cascade: deleting an order removes items, payments, adjustments, shares"
P -c "insert into payments(id,order_id,method,amount,paid_at,recorded_by) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000d1','cash',-50,now(),'$U'); insert into order_adjustments(id,order_id,label,amount,created_by) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000d1','x',-50,'$U'); insert into group_buy_costs(id,group_buy_id,kind,name,amount,currency,shared) values('00000000-0000-0000-0000-000000000aa1','$GB','customs','c',1950,'TWD',true); insert into cost_shares values('00000000-0000-0000-0000-000000000aa1','00000000-0000-0000-0000-0000000000d1',85); insert into tracking_numbers(id,order_id,number,note,created_by) values(gen_random_uuid(),'00000000-0000-0000-0000-0000000000d1',repeat('號',40),repeat('註',30),'$U'); insert into tracking_numbers(id,group_buy_id,number,created_by) values(gen_random_uuid(),'$GB',repeat('😀',40),'$U'); delete from orders; select 'left items/payments/adjustments/shares:', (select count(*) from order_items),(select count(*) from payments),(select count(*) from order_adjustments),(select count(*) from cost_shares); select 'left tracking numbers (domestic should be 0, overseas 1):', (select count(*) from tracking_numbers where order_id is not null),(select count(*) from tracking_numbers where group_buy_id is not null)"
echo "--- cascade: deleting a group buy removes its overseas tracking numbers"
P -c "delete from cost_shares; delete from group_buy_costs; delete from group_buys where id='$GB'; select 'left tracking numbers after the group buy:', (select count(*) from tracking_numbers)"
echo "--- share rounding formula (2*T*w+W)/(2*W) with T=1950, w=1000/2000/3000"
P -c "select w, (2*1950::bigint*w + 6000)/(2*6000) as share from (values (1000),(2000),(3000)) v(w)"
