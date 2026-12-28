# 正式上線清單（第一次上線）

照順序做，從上到下。每一項都有「確認：」，做完要看到那個結果才打勾。

- 部署的細節以 [deploy/README.md 的「正式環境」](README.md#正式環境) 為準，這裡只列步驟。
- 所有 `<網域>`、`<主機>`、`<管理者>`、`<圖片桶>`、`<備份桶>`、`<使用者 ID>`、`<要上線的分支>` 都要換成你自己的值。`<管理者>` 是主機上有 sudo 權限的登入帳號。`<主機>` 一律填**主機的 IP**，不要填網域：經過 Cloudflare 代理時，網域連不到主機的 SSH。
- 主機上的指令都標明身分：「管理者」是 `<管理者>` 登入後執行；「deploy」是 `<管理者>` 登入後先執行 `sudo -iu deploy`，再執行（第 4 節建好之後才能用；做完用 `exit` 回到管理者）。部署金鑰 `~/buygo-deploy` 只能部署，不能用來登入。
- 這份清單走的是經過 Cloudflare 代理的做法（建議）。不要經過 Cloudflare 的話，先看 [README 的「不經過 Cloudflare」](README.md#不經過-cloudflare)，那裡列出哪幾項要換掉。圖片不想放 R2、要放在自己主機的話，看 [README 的「自己存圖片」](README.md#自己存圖片)，也是一張要換掉的清單。
- 密碼、金鑰、token 不要貼到聊天、commit 或 repo。這份清單裡沒有任何實際值。
- 同一台主機之後想再放別的網站（用不同的網域，同一個 Caddy）是選擇性的，這份清單不用為它做任何事；要放時看 [README 的「同一個 Caddy 上的其他網站」](README.md#同一個-caddy-上的其他網站)。
- 本清單假設主機是 AlmaLinux 10（10.3 以上，內含 Podman 6）。第 4 節的指令 2026-12-17 在容器裡的 AlmaLinux 10.3 跑過（`ci-entry.sh`、部署金鑰與 `sudo -iu deploy` 是 2026-12-18），沒有在真的主機上跑過。價格與方案資料是 2026-12-14 查的，下單前要再查一次。

---

## 開始前先準備

- [ ] **讀一遍隱私權政策與服務條款，準備聯絡網址。** 兩頁由 agent 照程式的實際行為寫成，不是法律意見；要改內容，得在第 2 節推送之前改完。聯絡網址會公開在這兩頁，用表單或社群頁，要看得到對方留下的訊息。
  - 去哪裡：本機的 `/privacy` 與 `/terms`；聯絡網址在你選的表單或社群服務建立。
  - 確認：兩頁的內容你都同意；用沒登入的瀏覽器打得開聯絡網址，送一則測試訊息收得到。

- [ ] **依實際部署核對隱私權政策。** `/privacy` 寫的是建議的部署：連線經過 Cloudflare 的代理、圖片與資料庫備份放在 Cloudflare、備份保留約 14 天、登入有 Discord、LINE、Google 三種。
  你的部署不一樣時，要改那幾句，在第 2 節推送之前改完。逐項對照：
  - 誰代理連線：經過 Cloudflare（第 1 節），還是訪客直接連到主機（[README 的「不經過 Cloudflare」](README.md#不經過-cloudflare)）。
  - 圖片放哪裡：R2（第 3 節），還是自己的主機（[README 的「自己存圖片」](README.md#自己存圖片)）。
  - 備份放哪裡：`BUYGO_BACKUP_S3_ENDPOINT` 指到哪一家（R2 或別家的服務）。
  - 備份留多久：`backup.sh` 刪 14 天前的備份；你改了天數，政策裡的「約 14 天」也要改。
  - 開了哪幾種登入：`.env` 裡有填的幾家。
  - 去哪裡：`/privacy` 的檔案是 `web/src/app/features/legal/privacy-page.component.html`。
  - 確認：本機打開 `/privacy`，上面五項的說明都和你實際的設定相同；用建議的部署（Cloudflare 代理、R2、三家登入）而且不改備份天數的話，不用改。

---

## 1. 帳號與網域

- [ ] **買網域。** 在你選的註冊商買 `<網域>`。
  - 去哪裡：你選的網域註冊商網站。
  - 確認：註冊商的帳號裡看得到 `<網域>`，到期日在未來。

- [ ] **把網域加進 Cloudflare。** 讓 DNS 交給 Cloudflare。
  - 去哪裡：Cloudflare 儀表板，加入網站 `<網域>`。
  - 確認：Cloudflare 的網域頁顯示這個網域已啟用。

- [ ] **把 nameserver 改成 Cloudflare 給的兩組。**
  - 去哪裡：註冊商的 nameserver 設定（名稱依註冊商而定）。
  - 確認：在自己電腦執行 `dig NS <網域> +short`，回傳的是 Cloudflare 的 nameserver。

---

## 2. 推送到 GitHub

目前專案沒有 remote。工作在本機的分支上，一個疊在另一個上面，由你選要上線的那一個（最新的那一個包含其他全部）；下面寫成 `<要上線的分支>`。`main` 是它的祖先，所以 `main` 可以直接快轉過去，不需要 PR。先執行 `/usr/bin/git log --oneline -1 <要上線的分支>`，確認那是你要上線的最後一個提交。只有已 commit 的內容會上去；未追蹤的 `.claude/launch.json` 不會進 repo，也不要加進去。先執行 `/usr/bin/git status --short`，除了它之外要沒有其他輸出；有的話先請 agent 提交，不然切換分支會失敗。

- [ ] **確認公開的 GitHub 儲存庫。** `hatsubosi/buygo` 在 2026-12-06 已經建好，是空的，看一眼「確認」那一項就好；要重建才照下面做。 Visibility 選 Public（專案以 AGPL-3.0 開源），名稱用 `buygo`：網站上的「原始碼」連結指到 `https://github.com/hatsubosi/buygo`（`web/src/app/core/layout/site-links.ts` 的 `SOURCE_URL`），名稱不同就要先改那裡。擁有者必須是 `hatsubosi`，因為映像名稱是 `ghcr.io/hatsubosi/...`。若 `hatsubosi` 不是你的個人帳號，你需要有在那裡建立儲存庫的權限。不要勾選加 README 或 .gitignore。雜湊演算法（hash algorithm）要是 SHA-256：這個專案的物件格式是 SHA-256，遠端是 SHA-1 的話推送會被拒絕（`the receiving end does not support this repository's hash algorithm`），而且建立之後不能改。
  - 去哪裡：GitHub 右上角 + → New repository，Owner 選 `hatsubosi`。
  - 確認：網址是 `https://github.com/hatsubosi/buygo`，頁面是空的儲存庫，名稱旁邊寫著 Public。`GIT_TRACE_PACKET=1 /usr/bin/git ls-remote https://github.com/hatsubosi/buygo.git 2>&1 | grep -o 'object-format=[a-z0-9]*' | sort -u` 印出 `object-format=sha256`（2026-12-28 查過是這樣）。

- [ ] **本機把 `main` 快轉到功能分支，加 remote，推送 `main`。**
  - 去哪裡：你電腦上專案根目錄的終端機。
  - 指令：
    - `/usr/bin/git log --oneline -1 <要上線的分支>`（快轉之前再確認一次）
    - `/usr/bin/git switch main && /usr/bin/git merge --ff-only <要上線的分支>`
    - `/usr/bin/git remote add origin git@github.com:hatsubosi/buygo.git`
    - `/usr/bin/git push -u origin main`
  - 確認：`merge --ff-only` 沒有報錯；GitHub 的儲存庫頁顯示分支 `main` 和你的提交。

- [ ] **打開私下回報漏洞的功能。** `SECURITY.md` 請人用它，沒打開的話對方找不到按鈕。
  - 去哪裡：GitHub 儲存庫 → Settings → Security and quality 底下的 Advanced Security → Private vulnerability reporting → Enable。
  - 確認：沒登入你帳號的瀏覽器（用另一個 GitHub 帳號登入）在儲存庫的 Advisories 頁看得到「Report a vulnerability」。

- [ ] **記下要上線的完整提交雜湊。** 第 8 節要用。
  - 去哪裡：專案根目錄的終端機：`/usr/bin/git rev-parse HEAD`。
  - 確認：輸出是 64 個字元，和 GitHub 上 `main` 最新提交的雜湊相同。

- [ ] **確認推送 `main` 觸發的 Actions 全部綠燈。**
  - 去哪裡：GitHub → Actions，篩選 `main` 分支。
  - 預期會跑的 workflow（依各檔的 `on:`）：
    - 每次推送 `main` 都跑：`Images`、`End-to-end`、`Gitleaks`。
    - 有路徑篩選，檔案符合才跑：`Backend`（`api/**`、`proto/**`）、`Frontend`（`web/**`、`proto/**`、`deploy/**`）、`Proto`（`proto/**`、`buf*.yaml`、產生的檔案等）、`Deploy scripts`（`deploy/**`、`web/src/index.html`、它自己的 workflow 檔）。
    - 不會自動跑：`Deploy`，只能手動執行（第 8 節）。
    - 2026-12-28 第一次推送時 `Backend` 與 `Proto` 沒有跑起來。兩個都可以手動執行：Actions → 選 `Backend` 或 `Proto` → Run workflow，分支選 `main`。
    - 同一天 `Images` 在 Push 那一步失敗了兩次（`error from registry: denied`）：`buygo-api`、`buygo-web` 兩個套件第一次被推時各被拒絕一次，套件仍然建了出來，對失敗的那次執行按 Re-run failed jobs 之後通過。
  - 確認：`Images`、`End-to-end`、`Gitleaks` 是綠的，實際跑起來的其他 workflow 也是綠的。沒跑起來的路徑篩選項目不算失敗。

- [ ] **確認映像已推上 GitHub Packages。**
  - 去哪裡：GitHub 的 hatsubosi → Packages。
  - 確認：`buygo-api` 與 `buygo-web` 兩個套件都存在，而且有上面記下的雜湊當 tag。

- [ ] **把兩個套件改成公開。** 第一次發佈的套件一律是私有的，就算儲存庫是公開的也一樣；改成公開後主機不用登入就能拉。改了就不能再改回私有。
  - 去哪裡：`buygo-api`、`buygo-web` 各做一次：套件頁 → Package settings → Danger Zone → Change visibility → Public，輸入套件名稱確認。
  - 確認：在你的電腦執行 `docker logout ghcr.io`，再 `docker pull --platform linux/amd64 ghcr.io/hatsubosi/buygo-api:<雜湊>` 與 `buygo-web` 那一個，都拉得下來。

---

## 3. Cloudflare R2（圖片與備份）

圖片桶與備份桶是兩個桶。備份裡有收件人的姓名、電話與地址，**不要**和圖片放同一個桶。

- [ ] **建立圖片桶 `<圖片桶>`。**
  - 去哪裡：Cloudflare 儀表板 → R2 object storage → 建立儲存桶。
  - 確認：桶清單看得到 `<圖片桶>`。

- [ ] **圖片桶接自訂網域 `img.<網域>`，公開讀取。** 網域必須已在同一個 Cloudflare 帳號裡（第 1 節）。
  - 去哪裡：`<圖片桶>` → Settings 分頁 → Custom Domains → Add，填 `img.<網域>`，Continue，看過 DNS 記錄後按 Connect Domain。
  - 確認：狀態從 Initializing 變成 Active（要幾分鐘；不動時，用桶旁 `...` 選單的 Retry connection）。再執行 `curl -sI https://img.<網域>/`，有 HTTP 回應（空桶回 404 也算正常）。

- [ ] **建立備份桶 `<備份桶>`，保持私有。** 不開公開讀取，不接自訂網域。
  - 去哪裡：同上，建立儲存桶。
  - 確認：`<備份桶>` 的 Settings 裡沒有公開讀取，Custom Domains 是空的。

- [ ] **備份桶不要加「到期就刪除」的生命週期規則。** 舊的備份由 `backup.sh` 自己刪：它在這一次的備份上傳成功之後，才刪掉 14 天前的 `buygo-….dump`。
  桶的規則不看備份有沒有成功，備份停了兩週，它會把最後幾份好的也刪光，而且沒有人會知道。
  - 去哪裡：`<備份桶>` → Settings → Object Lifecycle Rules。
  - 確認：規則清單是空的。

- [ ] **建立兩把 API 金鑰：圖片桶一把、備份桶一把。** 每把都選 Object Read & Write，並限定只能用一個桶。
  - 去哪裡：R2 object storage 的 Overview → Account Details → API Tokens 旁的 Manage → Create Account API token（或 Create User API token）。Permissions 選 Object Read & Write，再選「scope your token to a set of buckets」的那個桶選項，只選一個桶。
  - 確認：建立後把 Access Key ID 與 Secret Access Key 存進密碼管理工具；Secret 只會顯示一次。備份那把之後只放主機的 `.env`，不放 GitHub。

- [ ] **記下 R2 的端點。** 格式是 `https://<帳號 ID>.r2.cloudflarestorage.com`。
  - 去哪裡：Cloudflare 官方說明的「找帳號 ID」頁（見來源）；帳號 ID 在儀表板的位置未查證，以畫面為準。
  - 確認：端點格式和上面一致，之後填進 `.env` 的 `BUYGO_S3_ENDPOINT`。

---

## 4. 主機（VPS）

- [ ] **比價，決定主機方案。** 2GB 方案每月要在 15 美元內。
  - 2026-12-14 查到的價格（下單前要重查）：
    - DigitalOcean Basic Droplet 2 GiB、1 vCPU、50 GiB SSD：每月 12 美元。可用區域表顯示 Basic 在 SGP1（新加坡）可用；表上沒有東京。
    - Hetzner 新加坡 CPX12（1 vCPU、2 GB、40 GB）：每月 €15.99，未含稅。依匯率與稅會超過 15 美元。
  - 去哪裡：各家的價格頁。
  - 確認：你寫下選定方案的月費、地區與稅的算法。超過預算就先問 agent 再決定。

- [ ] **建立 VPS，安裝 AlmaLinux 10。** 建立時把你自己的 SSH 公鑰放進去。主機商若只給 `root`，先建一個有 sudo 的帳號當 `<管理者>`。
  - 去哪裡：你選的主機商後台；選單裡沒有 AlmaLinux 10 就先問 agent。
  - 確認：你的電腦用 `ssh <管理者>@<主機>` 登得進去，`sudo -v` 可用，`cat /etc/almalinux-release` 是 10.3 以上。

- [ ] **更新系統，安裝需要的套件。**（管理者）
  - 指令：`sudo dnf -y upgrade`，再 `sudo dnf -y install podman firewalld cronie dnf-automatic nano python3`，然後 `sudo systemctl enable --now crond`，最後 `sudo reboot`。
  - 確認：重新登入後，`podman --version` 是 6 以上；`getenforce` 印出 `Enforcing`（維持這樣，不要關）。

- [ ] **設定自動更新。**（管理者）需要重開機的更新會自動重開，網站中斷約一分鐘。
  - 指令：`sudo sed -i 's/^reboot = .*/reboot = when-needed/' /etc/dnf/automatic.conf`，再 `sudo systemctl enable --now dnf-automatic-install.timer`。
  - 確認：`grep '^reboot =' /etc/dnf/automatic.conf` 印出 `reboot = when-needed`；`systemctl list-timers dnf-automatic-install.timer` 看得到下次執行的時間。

- [ ] **建立 2 GiB 的 swap 檔。**（管理者）記憶體用完時給主機一點緩衝，不必馬上殺掉行程；容器本身不能用它（[README 的「記憶體」](README.md#記憶體)）。用 `dd` 建（`fallocate` 建的檔案在某些檔案系統上不能當 swap）。演練沒有做這一步。
  - 先看：`swapon --show` 沒有輸出（主機商已經給了 swap 的話，記下大小，問 agent 要不要再加）；`df -h /` 的可用空間超過 10 GB。
  - 指令：`sudo dd if=/dev/zero of=/swapfile bs=1M count=2048 status=progress`，`sudo chmod 600 /swapfile`，`sudo mkswap /swapfile`，`sudo swapon /swapfile`，
    再 `echo '/swapfile none swap defaults 0 0' | sudo tee -a /etc/fstab`（重開機後也開著）。
  - 確認：`swapon --show` 有一行 `/swapfile`，`SIZE` 是 `2G`；`free -m` 的 `Swap:` 那一行 total 約 `2047`；`grep swapfile /etc/fstab` 只有一行；`ls -l /swapfile` 是 `-rw-------`，擁有者 `root root`。

- [ ] **讓主機少用 swap：`vm.swappiness=10`。**（管理者）記憶體還夠時盡量不換出去，只在真的不夠時用。
  - 指令：`echo 'vm.swappiness = 10' | sudo tee /etc/sysctl.d/90-buygo-swap.conf`，再 `sudo sysctl --system`。
  - 確認：`sysctl vm.swappiness` 印出 `vm.swappiness = 10`；重開機之後（第 8 節的重開機那一項）再看一次，還是 `10`。

- [ ] **停用 `systemd-oomd`（有裝的話）。**（管理者）它在記憶體壓力大時會一次殺掉整個單元，可能挑中資料庫；容器的上限已經讓失控的那一個自己被殺（[README 的「記憶體」](README.md#記憶體)）。
  - 先看：`systemctl is-active systemd-oomd`。
  - 印出 `inactive` 或 `unknown`（沒有裝，乾淨的 AlmaLinux 10 是這樣）：不用做什麼。印出 `active`：`sudo systemctl disable --now systemd-oomd.service systemd-oomd.socket`，再 `sudo systemctl mask systemd-oomd.service systemd-oomd.socket`。
  - 確認：`systemctl is-active systemd-oomd` 不是 `active`；`systemctl is-enabled systemd-oomd` 是 `masked`、`disabled`，或說找不到這個單元。

- [ ] **設定防火牆：80 與 443 只讓 Cloudflare 連，其餘只留 SSH。**（管理者）防火牆的腳本與 Cloudflare 的位址清單放在屬於 root 的地方，`deploy` 改不了（[README 的「Cloudflare 的位址」](README.md#cloudflare-的位址)）。
  - 你的電腦，在 repo 根目錄：`scp deploy/firewall.sh deploy/cloudflare-ips.txt deploy/cloudflare-ips-update.sh deploy/cloudflare-ips-check.py deploy/systemd/buygo-cloudflare-ips.* <管理者>@<主機>:`。
  - 主機：
    - `sudo install -d -m 755 -o root -g root /usr/local/lib/buygo /etc/buygo`
    - `sudo install -m 755 -o root -g root ~/firewall.sh ~/cloudflare-ips-update.sh ~/cloudflare-ips-check.py /usr/local/lib/buygo/`
    - `sudo install -m 644 -o root -g root ~/cloudflare-ips.txt /etc/buygo/cloudflare-ips.txt`
    - `sudo systemctl enable --now firewalld`，再 `sudo /usr/local/lib/buygo/firewall.sh cloudflare`。
  - 確認：印出的 `services` 只有 `ssh`（可能還有 `dhcpv6-client`），`ports` 是空的，`rich rules` 有四條。**另開一個終端機**確認 SSH 還能登入，再關掉原本的。
    `ls -l /usr/local/lib/buygo /etc/buygo` 的每一個檔案擁有者都是 `root root`，權限是 `-rwxr-xr-x` 或 `-rw-r--r--`。

- [ ] **每週更新 Cloudflare 的位址清單。**（管理者）主機每週以 root 抓 Cloudflare 公布的清單，檢查過才同時換掉防火牆與 Caddy 的那一份（[README 的「Cloudflare 的位址」](README.md#cloudflare-的位址)）。
  - 主機：`sudo install -m 644 -o root -g root ~/buygo-cloudflare-ips.service ~/buygo-cloudflare-ips.timer /etc/systemd/system/`，`sudo systemctl daemon-reload`，`sudo systemctl enable --now buygo-cloudflare-ips.timer`，
    再 `rm ~/firewall.sh ~/cloudflare-ips.txt ~/cloudflare-ips-update.sh ~/cloudflare-ips-check.py ~/buygo-cloudflare-ips.service ~/buygo-cloudflare-ips.timer`。
  - 確認：`systemctl list-timers buygo-cloudflare-ips.timer` 看得到下次執行的時間（週二台灣時間 04:00 到 05:00 之間）。第一次手動執行在第 8 節，部署之後。
  - 主機商後台若另有防火牆，也要放行 22、80、443。

- [ ] **建立部署使用者 `deploy` 與部署目錄。**（管理者）它沒有 sudo，容器都用它的身分執行。
  - 指令：`sudo useradd -m deploy`；`sudo loginctl enable-linger deploy`；`sudo install -d -o deploy -g deploy /opt/buygo /opt/buygo/deploy`。
  - 確認：`loginctl show-user deploy -p Linger` 印出 `Linger=yes`；`grep deploy /etc/subuid` 有一行；`ls -ld /opt/buygo/deploy` 的擁有者是 `deploy deploy`。

- [ ] **確認 `deploy` 的容器可以設記憶體上限。**（管理者）單元檔的上限要靠 cgroup 的記憶體控制器交給 `deploy` 的 systemd；沒有的話上限不生效，容器照常啟動，不會報錯。
  - 指令：`u=$(id -u deploy); cat /sys/fs/cgroup/user.slice/user-$u.slice/user@$u.service/cgroup.controllers`。
  - 確認：輸出裡有 `memory`（AlmaLinux 10.3 是 `cpu memory pids`）。
  - 沒有 `memory` 時：`sudo mkdir -p /etc/systemd/system/user@.service.d`，`printf '[Service]\nDelegate=memory pids cpu cpuset\n' | sudo tee /etc/systemd/system/user@.service.d/delegate.conf`，`sudo systemctl daemon-reload`，再 `sudo systemctl restart user@$(id -u deploy).service`（或重開機），然後再看一次。

- [ ] **放上部署的入口 `ci-entry.sh`。**（管理者）GitHub 的部署金鑰在主機上只能執行它，它只接受「部署某個版本」（[README 的「部署金鑰能做什麼」](README.md#部署金鑰能做什麼)）。它屬於 root，部署不會換掉它；之後它改了，照 README 那一節再放一次。
  - 你的電腦，在 repo 根目錄：`scp deploy/ci-entry.sh <管理者>@<主機>:`。
  - 主機：`sudo install -m 755 -o root -g root ~/ci-entry.sh /opt/buygo/deploy/ci-entry.sh`，再 `rm ~/ci-entry.sh`。
  - 確認：`ls -l /opt/buygo/deploy/ci-entry.sh` 是 `-rwxr-xr-x`，擁有者是 `root root`。

- [ ] **產生部署專用的 SSH 金鑰，把公鑰裝給 `deploy`，限定它只能部署。** 這把金鑰不設密碼，因為 Actions 無法輸入密碼；它和備份金鑰無關。它那一行前面加上 `restrict,command="…"`，所以不能登入、不能執行別的指令、不能傳檔或轉送埠。
  - 你的電腦：`ssh-keygen -t ed25519 -f ~/buygo-deploy -N ""`，再 `scp ~/buygo-deploy.pub <管理者>@<主機>:/tmp/buygo-deploy.pub`。
  - 主機（管理者）：
    - `sudo install -d -m 700 -o deploy -g deploy /home/deploy/.ssh`
    - `sed 's|^|restrict,command="/opt/buygo/deploy/ci-entry.sh" |' /tmp/buygo-deploy.pub > /tmp/authorized_keys`
    - `sudo install -m 600 -o deploy -g deploy /tmp/authorized_keys /home/deploy/.ssh/authorized_keys`
    - `rm /tmp/buygo-deploy.pub /tmp/authorized_keys`
  - 確認：`sudo ls -ld /home/deploy/.ssh` 是 `drwx------` 且擁有者是 `deploy deploy`；`sudo ls -l /home/deploy/.ssh/authorized_keys` 是 `-rw-------`；`sudo cat /home/deploy/.ssh/authorized_keys` 只有一行，開頭是 `restrict,command="/opt/buygo/deploy/ci-entry.sh" ssh-ed25519`。
    你的電腦執行 `ssh -i ~/buygo-deploy deploy@<主機> hostname`：不用輸入密碼，印出 `ci-entry: refused: not "deploy <full commit hash> <sha256:web digest> <sha256:api digest>": hostname`，**不會**印出主機名稱（`echo $?` 是 `2`）。印出主機名稱表示限制沒生效，回頭看那一行。

- [ ] **Cloudflare：先把加密模式設成「完全（嚴格）」，再關掉會改動網頁的功能。** 網站只允許自己的指令碼，Cloudflare 插進來的會被瀏覽器擋下。
  - 去哪裡：Cloudflare 儀表板 → `<網域>`。各功能的確切位置以畫面為準，可用儀表板的搜尋。
  - SSL/TLS 的加密模式：選「完全（嚴格）」（Full (strict)）。
  - 關閉：Always Use HTTPS（網站自己會轉到 https；開著會擋住第一次申請憑證）、Rocket Loader、Email Address Obfuscation（預設是開的）、Web Analytics 的自動插入、Bot Fight Mode（也會擋掉使用者的 AI agent 呼叫 API）。
  - 確認：加密模式顯示「完全（嚴格）」，上面五項都是關閉。

- [ ] **Cloudflare 新增 A 記錄，指到主機，代理狀態設為「已代理」（橘色雲）。**
  - 去哪裡：Cloudflare 儀表板 → `<網域>` → DNS → Records → Add record。Type 選 A，Name 填 `@`，IPv4 填主機的 IP，Proxy status 選「已代理」。不要另外建一筆直接指到主機 IP 的「僅 DNS」記錄，那會公開主機的位址。
  - 確認：`dig +short <網域>` 回傳的**不是**主機的 IP（是 Cloudflare 的）。部署之前打開網站會看到 Cloudflare 的錯誤頁，這是正常的。

---

## 5. 登入方式（Discord、LINE、Google）

三家的回呼網址要完整寫出，和網站的 `https://<網域>` 完全一致，不能多斜線，不能用 http。網站要求的 scope（`api/internal/adapter/oauth/providers.go`）：Discord `identify email`，LINE `openid profile email`，Google `openid email profile`。

- [ ] **Discord：加入正式的回呼網址。**
  - 去哪裡：Discord Developer Portal（discord.com/developers/applications）→ 你的應用程式 → OAuth2 → Redirects。Discord 官方文件只說「註冊你建立應用程式時填的網址」，沒寫確切的標籤，以畫面為準。
  - 要加的網址：`https://<網域>/auth/discord/callback`
  - 確認：清單看得到這一行。Client ID 與 Client Secret 存進密碼管理工具。

- [ ] **LINE：加入正式的回呼網址。**
  - 去哪裡：[LINE Developers Console](https://developers.line.biz/console/) → 你的 provider → LINE Login channel → LINE Login 分頁，Callback URL。
  - 要加的網址：`https://<網域>/auth/line/callback`
  - 確認：清單看得到這一行。Channel ID 與 Channel secret 存進密碼管理工具。

- [ ] **LINE：建議申請 email 權限（不是必要）。** 網站會要求 `email` scope，但沒有 email 也能登入：程式只在有 email 時存它，沒有就留空，資料庫欄位可為空，系統不用 email 辨識使用者。LINE 官方文件沒寫「沒核准時要求 email 會怎樣」（會拒絕還是只是不給），所以這裡不保證行為。
  - 去哪裡：LINE Developers Console → 你的 channel → Basic settings → OpenID Connect → Apply。同意條款並上傳一張截圖，說明用途。
  - 確認：Email address permission 顯示 Applied。若不申請，上線後用 LINE 登入一次，確認能成功（第 10 節的登入測試會涵蓋）；被拒絕就回來申請。

- [ ] **LINE：發布 channel。** 新 channel 預設是 Developing，只有 Admin 與 Tester 能登入。發布後不能改回 Developing。
  - 去哪裡：LINE Developers Console → 你的 channel，點上方的「Developing」狀態，再確認發布。
  - 確認：channel 狀態不再是 Developing，一般使用者可以登入。

- [ ] **Google：建立正式的 Web 應用程式 OAuth client。**
  - 去哪裡：Google Cloud Console → Google Auth Platform → Clients → 建立 client，類型選 Web application。
  - 要加的 Authorized redirect URI：`https://<網域>/auth/google/callback`。若介面要求，也加 Authorized JavaScript origins：`https://<網域>`。
  - 確認：client 的詳細頁列出 `https://<網域>/auth/google/callback`。Client ID 與 Client secret 存進密碼管理工具。

- [ ] **Google：填寫 Branding。** 應用程式名稱、支援 email、授權網域 `<網域>`、首頁網址 `https://<網域>`、隱私權政策 `https://<網域>/privacy`、服務條款 `https://<網域>/terms`。Google 官方說明寫「These links are required for all external production apps」（首頁、隱私權政策、服務條款連結，外部的正式應用程式都要）；政策要放在和首頁同一個網域；首頁不能只是登入頁。
  - 去哪裡：Google Auth Platform → Branding。
  - 確認：儲存成功，沒有錯誤訊息，隱私權政策網址可從外部開啟。

- [ ] **Google：把應用程式發布到正式環境（移出 Testing）。** Testing 狀態最多 100 位測試使用者。官方說明：只要求姓名、email、profile 範圍的應用程式不會有警告，授權也不會在 7 天後過期；而「只用非敏感 scope 時，不強制通過驗證」。Google 的 scope 總表沒有把 `openid`、`email`、`profile` 標成敏感，但沒有一句明確寫「這三個是非敏感」。要在同意畫面顯示應用程式名稱與 logo，需要做較輕的品牌驗證。
  - 去哪裡：Google Auth Platform → Audience → Publish app。
  - 確認：Audience 頁顯示 publishing status 為 In production。Publish app 按不下去，或出現要求送審的訊息，就停下來問 agent。

---

## 6. 主機上的 `.env`

部署流程不會替你建立 `.env`，所以先把範本複製到主機再填。

- [ ] **把範本放到主機，屬於 `deploy`，權限 600。**
  - 你的電腦，在 repo 根目錄：`scp deploy/.env.production.example <管理者>@<主機>:`。
  - 主機（管理者）：`sudo install -m 600 -o deploy -g deploy ~/.env.production.example /opt/buygo/deploy/.env`，再 `rm ~/.env.production.example`。
  - 確認：主機（deploy）執行 `ls -l /opt/buygo/deploy/.env`，顯示 `-rw-------`，擁有者是 `deploy deploy`。

- [ ] **在主機產生兩個隨機值。**（deploy）第一個是 cookie 金鑰，第二個是資料庫密碼。
  - 指令：`openssl rand -base64 32`（給 `BUYGO_COOKIE_KEY`），`openssl rand -hex 24`（給 `DB_PASSWORD`）。
  - 確認：兩段輸出都有內容。值只貼進 `.env`，不要貼到聊天。

- [ ] **填好 `.env`。**（deploy）`nano /opt/buygo/deploy/.env`。範本已填好 `APP_ENV`、`DB_USER`、`DB_NAME`、`DB_SSLMODE`。要你填的有 18 個：
  - `BUYGO_SITE_ORIGIN=https://<網域>`（結尾沒有斜線）、`BUYGO_CONTACT_URL`（聯絡網址，一定要 https）、`BUYGO_COOKIE_KEY`、`DB_PASSWORD`
  - `BUYGO_S3_ENDPOINT`、`BUYGO_S3_BUCKET`、`BUYGO_S3_ACCESS_KEY_ID`、`BUYGO_S3_SECRET_ACCESS_KEY`（圖片桶與圖片金鑰）
  - `BUYGO_IMAGE_PUBLIC_BASE_URL=https://img.<網域>`（一定要 https，結尾沒有斜線）
  - `BUYGO_BACKUP_S3_BUCKET`、`BUYGO_BACKUP_S3_ACCESS_KEY_ID`、`BUYGO_BACKUP_S3_SECRET_ACCESS_KEY`（備份桶與備份金鑰）
  - `BUYGO_DISCORD_CLIENT_ID`、`BUYGO_DISCORD_CLIENT_SECRET`、`BUYGO_LINE_CLIENT_ID`、`BUYGO_LINE_CLIENT_SECRET`、`BUYGO_GOOGLE_CLIENT_ID`、`BUYGO_GOOGLE_CLIENT_SECRET`
  - 各變數的意思見 [algorithms.md 的 A-13](../docs/algorithms.md)。不要設 `BUYGO_DEV_LOGIN`。
  - 確認（只印名稱，不印值）：
    - `grep -E '^[A-Z][A-Z0-9_]*=[[:space:]]*$' /opt/buygo/deploy/.env | cut -d= -f1` 沒有輸出（這個指令在範本上會印出上面那 18 個名稱）。
    - `grep -c '^BUYGO_DEV_LOGIN' /opt/buygo/deploy/.env` 輸出 `0`（範本的註解裡有這個字，所以要用行首比對）。
    - `grep -v '^#' /opt/buygo/deploy/.env | grep -c "[\"']"` 輸出 `0`（值照字面使用，不能加引號）。
  - 這時主機上還沒有 `check-settings.sh`（腳本是第一次部署時從映像換上去的），所以現在沒有地方預先檢查。第一次部署的 `deploy.sh` 在改任何東西之前做同一個檢查（`admin check-config`，見 [README 的「日常部署」](README.md#日常部署與退回上一版)）：
    `.env` 有錯時 Deploy 工作變紅，日誌裡列出錯在哪（只寫哪個設定、錯在哪，不印值；`admin check-config` 一行一個全部列出，少了必填的設定或值帶引號時腳本在那之前就停：帶引號的名稱全部印在一行，少的設定只印第一個），主機上什麼都沒變，改好 `.env` 再執行一次就好。格式正確、其實不對的值（打錯的密鑰、不存在的桶）它看不出來。

- [ ] **把 `.env` 的密鑰與部署金鑰留一份在主機以外。**（你的電腦）主機全毀時 `.env` 跟著不見；清單與丟了的後果在 [README 的「主機以外要留一份的東西」](README.md#主機以外要留一份的東西)。
  - 去哪裡：你的密碼管理工具。放：備份桶的金鑰（`BUYGO_BACKUP_S3_*`）、圖片桶金鑰、三家登入的 ID 與密鑰、`BUYGO_COOKIE_KEY`（選擇性）、`~/buygo-deploy` 部署私鑰，以及 Cloudflare 與 GitHub 的登入。不要放儲存庫、聊天或雲端筆記。
  - 確認：密碼管理工具裡逐項找得到上面這些（只看有沒有，不要貼出來）；把 `.env` 的每個非空變數對一遍，沒有「只在主機上」的密鑰。

---

## 7. GitHub Actions 的 secrets

只放部署用的三個值。備份金鑰不放這裡。部署金鑰在第 4 節已限定只能部署：偷到它的人不能讀 `.env`、不能執行指令，但還是能部署映像倉庫裡任何一個版本（[README 的「部署金鑰能做什麼」](README.md#部署金鑰能做什麼)）。

- [ ] **產生主機的 known hosts，並核對指紋。**
  - 你的電腦：`ssh-keyscan <主機> > ~/buygo-known-hosts.txt`，再 `ssh-keygen -lf ~/buygo-known-hosts.txt`。
  - 主機（管理者）：`sudo ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`。
  - 確認：兩邊 ed25519 的指紋相同。

- [ ] **在 GitHub 新增三個 repository secret。**
  - 去哪裡：GitHub 儲存庫 → Settings → Secrets and variables → Actions → New repository secret。
  - 名稱與內容：
    - `DEPLOY_SSH_TARGET`：`deploy@<主機>`
    - `DEPLOY_SSH_KEY`：`~/buygo-deploy` 私鑰的完整內容
    - `DEPLOY_KNOWN_HOSTS`：`~/buygo-known-hosts.txt` 的完整內容
  - 確認：清單看得到這三個名稱，值不會顯示，而且沒有 `BUYGO_BACKUP_` 開頭的 secret。

---

## 8. 第一次部署

- [ ] **執行 Deploy workflow，填入完整提交雜湊。**
  - 去哪裡：GitHub → Actions → Deploy → Run workflow，分支選 `main`，tag 填第 2 節記下的 64 字元雜湊。它會先確認該提交在 `main` 上，再對同一個提交跑 End-to-end。
  - 確認：check、e2e、digests、deploy 四個工作都是綠的。

- [ ] **之後每次改 `.env`，先檢查再部署。**（deploy）現在 `check-settings.sh` 已經在主機上，用它試一次，也看一次平常的樣子。
  - 指令：`/opt/buygo/deploy/check-settings.sh`。
  - 確認：第一行是 `settings ok`，後面幾行是環境、網站網址、登入方式、圖片儲存、資料庫連線數、代理、寄信與 Discord 頻道，不含任何密鑰。

- [ ] **在主機看部署紀錄與容器狀態。**（deploy）
  - 指令：`tail -n 20 /opt/buygo/deploy/deployed.log && podman ps`。
  - 確認：`deployed.log` 最後一行是這次的雜湊加 `ok`；`buygo-db`、`buygo-api` 顯示 `healthy`，`buygo-web` 是 `Up`。失敗時看 `podman logs --tail 100 buygo-api`；憑證申請不到時看 `podman logs --tail 100 buygo-web`。

- [ ] **確認 API 的健康檢查失敗時會被重啟。**（deploy）卡住不結束的 API 不會自己好，要靠這個設定殺掉它、讓 systemd 重啟。
  - 指令：`podman inspect buygo-api --format '{{.Config.HealthcheckOnFailureAction}}'`。
  - 確認：輸出 `kill`（單元檔的 `HealthOnFailure=kill`；2026-12-18 在演練環境用 Podman 6.1 把 API 凍住，約 2 分鐘後它被殺掉並重新啟動）。輸出 `none` 表示主機上是舊的單元檔，重新部署。

- [ ] **確認記憶體上限生效，資料庫用的是調過的設定。**（deploy）
  - 指令：`podman inspect --format '{{.Name}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}}' buygo-api buygo-web buygo-db`（自己存圖片時再加 `buygo-storage`），
    再 `podman stats --no-stream --format '{{.Name}} {{.MemUsage}}'`，再 `podman exec buygo-db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "SHOW max_connections" -c "SHOW shared_buffers"'`。
  - 確認：第一個指令是 `buygo-api 805306368 805306368`、`buygo-web 134217728 134217728`、`buygo-db 0 0`（`buygo-storage 268435456 268435456`），兩個數字相同表示容器不能用 swap；
    `podman stats` 裡 `buygo-api` 是 `… / 805.3MB`、`buygo-web` 是 `… / 134.2MB`（`buygo-db` 是主機的全部記憶體，表示沒有上限）；最後印出 `40` 與 `128MB`。
    API 那一行是 `0 0` 表示上限沒生效，回頭看第 4 節「確認 `deploy` 的容器可以設記憶體上限」。

- [ ] **確認網站有 HTTPS 憑證。**
  - 你的電腦：`curl -sI https://<網域>`。
  - 確認：第一行是 `HTTP/2 200`（或 `HTTP/1.1 200`），而且有 `cf-ray` 這一行。看到 525 或 526 表示主機上的憑證還沒好。

- [ ] **手動跑一次每週的 Cloudflare 位址更新。**（管理者）
  - 指令：`sudo systemctl start buygo-cloudflare-ips.service`，再 `journalctl -t buygo-cloudflare-ips -n 1 --no-pager`。
  - 確認：那一行有 `unchanged (22 ranges)` 這類字。`changed: added …` 表示 repo 的清單比 Cloudflare 現在的舊，已經兩邊一起換上，也算通過。
    `refused` 或 `failed` 就看那一行寫的原因（[README 的「Cloudflare 的位址」](README.md#cloudflare-的位址)），解決之前不要往下做。

- [ ] **確認繞過 Cloudflare 連不到主機。**
  - 你的電腦：`for p in 80 443 8080 8443 5432; do nc -z -w 5 <主機> $p && echo "$p 開著"; done`。
  - 確認：沒有任何輸出。有的話停下來問 agent。

- [ ] **確認登出與重開機之後網站自己會回來。** 這一項只有在真的主機上才測得準。
  - 主機（管理者）：先確認沒有開著的 `sudo -iu deploy`（都 `exit` 了），再 `sudo reboot`。不要登入，等兩分鐘。
  - 確認：`https://<網域>` 打得開。之後（deploy）執行 `podman ps`，三個容器都在（自己存圖片時是四個）。

---

## 9. 上線後確認與第一位系統管理員

- [ ] **跑上線檢查（煙霧檢查）。** 它不登入，也不寫入任何資料。
  - 你的電腦（要有 Chrome；第一次先在 `web/` 執行 `npm ci`）：`cd web && SITE_PROXY=cloudflare BASE_URL=https://<網域> npm run e2e`；沒經過 Cloudflare 就不加 `SITE_PROXY`，沒開三家登入就加 `LOGINS=google` 這類。細節見 [web/e2e/README.md](../web/e2e/README.md)。
  - 它檢查：首頁回 200 而且畫得出標題；`/auth/providers` 回 `"dev_login":false` 並列出已開的登入方式；`/auth/dev/login` 回 404；每一家的 `/auth/{provider}/start` 都 302 到該家的授權網域；回應有 HSTS 與 `Referrer-Policy: same-origin`；分享連結的頁面有網址完整的 `og:image`；經過 Cloudflare 時回應帶 `cf-ray`。
  - 確認：最後一行是 `10 passed`。把輸出留著。沒過時看是哪一項，下一項的兩個指令可以看到原始回應。

- [ ] **確認登入設定與假登入已關閉。**
  - 你的電腦：`curl -s https://<網域>/auth/providers`，再 `curl -s -o /dev/null -w "%{http_code}\n" https://<網域>/auth/dev/login`。
  - 確認：第一個輸出含 `"dev_login":false` 並列出 discord、line、google；第二個輸出是 `404`。

- [ ] **用三家之中任一家登入一次，複製自己的「使用者 ID」。** 三家各登入一次的完整測試在第 10 節做。
  - 去哪裡：瀏覽器開 `https://<網域>`，登入後到個人頁 `/me`，「使用者 ID」旁按「複製」。
  - 確認：你已記下這串 ID。它不是密碼，但不要公開。

- [ ] **在主機把自己升為系統管理員。**（deploy）
  - 指令：`podman exec buygo-api admin promote <使用者 ID>`。
  - 確認：指令印出你的 ID 與顯示名稱。在瀏覽器重新整理頁面（不需要重新登入：API 每個請求都重新讀取目前的角色，網頁啟動時再向 API 問一次），主選單出現「系統管理」。

- [ ] **建立初始的匯率進位模板與規格模板。**
  - 去哪裡：網站 → 系統管理 → 模板，在「匯率進位模板」與「規格模板」兩區各按「新增」。
  - 確認：兩個清單各看得到剛建的模板。

- [ ] **授予需要的人「主辦人」角色。** 你自己不需要：系統管理員本來就能開團購（GB-01），而且系統管理員不能改自己的角色（AU-09）。
  - 去哪裡：網站 → 系統管理 → 使用者，找到那個人，在他那一列的「角色」下拉選單選「主辦人」，再按確認框的「改為主辦人」（電腦版與手機版相同）。對方要先登入過一次才找得到。
  - 確認：該使用者的角色選單顯示「主辦人」。

- [ ] **設定每天的備份排程。**（deploy）
  - 指令：`crontab -e`，加入這一行（時間是主機的時區）：
    `15 19 * * * /opt/buygo/deploy/backup.sh >> /opt/buygo/deploy/backup.log 2>&1`
  - 確認：`crontab -l` 有這一行。

- [ ] **手動跑一次備份。**（deploy）
  - 指令：`/opt/buygo/deploy/backup.sh >> /opt/buygo/deploy/backup.log 2>&1`。
  - 確認：`<備份桶>` 裡出現 `buygo-<UTC 時間>.dump`，而且 `backup.log` 沒有 `FAILED`（`backup FAILED` 是備份失敗；`clean-up of old backups FAILED` 是備份好了、但舊檔沒刪掉）。

- [ ] **隔天確認排程真的跑過。**（deploy）要等過了第一個排程時間，例如第二天早上。
  - 指令：`tail -n 5 /opt/buygo/deploy/backup.log`，再到 `<備份桶>` 看檔案清單（Cloudflare 儀表板 → R2 object storage → `<備份桶>` → Objects）。
  - 確認：`backup.log` 有一行 `backup ok: buygo-<UTC 時間>.dump`，時間是 cron 設定的時間換成 UTC；桶裡有同一個名字，而且它不是你昨天手動跑的那一份。看不到就是 cron 沒有跑：回頭看 `crontab -l`，以及 `systemctl status crond`（管理者）。

- [ ] **跑一次 `status.sh`。**（deploy）這是之後每週要做的檢查（[README 的「每週看一次」](README.md#每週看一次statussh)）；現在跑，確認一切就緒，也看一次平常的樣子。
  - 指令：`/opt/buygo/deploy/status.sh`。
  - 確認：最後一行是 `all ok`，結束狀態是 0（`echo $?`）。有 `ATTENTION` 的那一行就是要處理的項目；`last backup` 的 ATTENTION 表示上面兩步的備份還沒有成功，`Cloudflare addresses` 的表示第 8 節手動跑的那一次還沒有紀錄。
    沒有東西會通知你出問題：把「每週一次跑 `status.sh`」放進你的行事曆。

還原演練在第 10 節做。

---

## 10. 第一次部署之後的確認

完整的端對端測試（需要假登入）**不在正式主機上跑**，正式環境也絕不開假登入：它由部署前 CI 的端對端工作負責（同一個提交、同一份 compose、開發設定）。正式網址只跑不需要登入的煙霧檢查（第 9 節的上線檢查），需要登入的部分由你本人確認。

- [ ] **每一家有開的登入方式都登入成功一次。**
  - 去哪裡：瀏覽器開 `https://<網域>/login`，三家各用一個帳號登入，再登出。
  - 確認：每一家都回到網站、個人頁 `/me` 顯示你的名稱。
- [ ] **在正式主機上做過一次備份與還原。**（deploy）
  - 去哪裡：步驟在 [deploy/README.md](README.md#備份與還原)。還原會取代整個資料庫，所以趁網站裡還沒有真的資料時做。
    先讀那一節開頭：備份之後刪除自己的帳號，還原後會回來，要由你再刪一次；演練時也照第 2a 步列一次，熟悉做法。
  - 先建一筆有封面的團購（下面「連結預覽」那一項要用的就可以），**建好之後**再跑一次備份，用這份備份演練：第 3b 步的 `prune-images.sh --apply` 在資料庫沒有引用任何圖片時拒絕執行。
  - `restore.sh` 會寫下 `prune-hold`（暫停刪 `trash/` 裡的圖片），這之後 `status.sh` 的 `pictures clean-up` 是 ATTENTION，第 3b 步的 `--apply` 成功之後才回到 `OK`（[README 的「還原資料庫之後」](README.md#還原資料庫之後)）。
  - 確認：第 3b 步的 `--apply` 結束狀態是 0，`status.sh` 的 `pictures clean-up` 是 `OK`；還原後網站打得開、登入正常、剛才的備份檔與還原紀錄沒有錯誤；第 2a 步的指令都跑完，`deleted-since-backup.txt` 是空的（演練時沒有人刪除帳號），或裡面的帳號已經照第 3a 步刪掉。
- [ ] **連結預覽（第一次部署之後）。**
  - 先補做舊封面的預覽圖一次（deploy）：`podman exec buygo-api admin make-previews --apply`。新的主機沒有舊封面時，它什麼都不用做。
  - 貼四種連結到 LINE、Discord，Facebook 用 [Sharing Debugger](https://developers.facebook.com/tools/debug/)：有封面的團購、沒封面的團購、活動、「只限登入的人」的團購。
  - 確認：前三種顯示名稱與一行小字（有封面的顯示封面，沒封面的顯示品牌圖）；「只限登入的人」的只顯示通用的 BuyGo 卡片。
  - 經過 Cloudflare 時，看它有沒有擋掉這三家的爬蟲：網站的網域與圖片的網域都要看（卡片出不來或沒有圖，Sharing Debugger 會寫它拿到的狀態碼；Cloudflare 儀表板的 Security → Events 看被擋的請求）。

- [ ] **部署的那個提交，CI 的端對端工作是通過的。**
  - 去哪裡：GitHub → Actions → 該提交的 End-to-end。
  - 確認：綠的；記下連結。

---

## 未查證的項目

- LINE 沒核准 email 權限就要求 `email` scope 時，LINE 會拒絕授權還是只是不回 email：官方文件沒寫。我們的程式在沒有 email 時仍可登入，但沒有實測。
- Google 的 `openid`、`email`、`profile` 是否明確屬於「非敏感」：官方頁面沒有一句直接寫明；依 scope 總表未標示敏感推定。
- Discord 後台 OAuth2 → Redirects 的確切標籤：官方文件沒寫，以畫面為準。
- Google Cloud Console 的 Clients 與建立 client 的按鈕確切名稱：以畫面為準。
- R2 帳號 ID 在儀表板的確切位置：以畫面為準。
- DigitalOcean 可用區域表只確認 Basic 類別在 SGP1 可用，沒列單一尺寸；建立 Droplet 時以畫面為準。表上沒有東京。
- Let's Encrypt 從 80 埠驗證時，請求經過 Cloudflare 代理：Cloudflare 沒有官方說明，只有社群回報可行，我們沒有實測。憑證一直申請不到就停下來問 agent（替代做法是 Cloudflare 的 Origin CA 憑證）。
- SELinux 開啟（Enforcing）時的行為、真的重開機：演練用的容器測不到，第 8 節有對應的確認。
- Cloudflare 各功能的位置與預設值會變，以畫面為準；其他「阻擋 AI 機器人」一類的功能也可能擋掉使用者的 agent。
- Hetzner 的稅額與以美元計的實際金額：官方頁面只給未稅歐元。

## 來源

- Cloudflare 加密模式「完全（嚴格）」：https://developers.cloudflare.com/ssl/origin-configuration/ssl-modes/full-strict/
- Cloudflare 的位址清單：https://developers.cloudflare.com/fundamentals/concepts/cloudflare-ip-addresses/
- Cloudflare 會插入指令碼的功能：https://developers.cloudflare.com/waf/tools/scrape-shield/email-address-obfuscation/ 、https://developers.cloudflare.com/bots/additional-configurations/javascript-detections/
- 不用 root 的 Podman 與訪客位址：https://docs.podman.io/en/latest/markdown/podman-run.1.html
- LINE email 權限與 scope：https://developers.line.biz/en/docs/line-login/integrate-line-login/
- LINE ID token 的 email 欄位：https://developers.line.biz/en/docs/line-login/verify-id-token/
- LINE 發布 channel：https://developers.line.biz/en/docs/line-login/getting-started/
- Google Branding 頁（隱私權政策必填）：https://support.google.com/cloud/answer/15549049
- Google 驗證（只有非敏感 scope 時不強制）：https://support.google.com/cloud/answer/13463073
- Google scope 總表：https://developers.google.com/identity/protocols/oauth2/scopes
- Google 發布應用程式（Audience）：https://support.google.com/cloud/answer/15549945
- R2 自訂網域：https://developers.cloudflare.com/r2/buckets/public-buckets/
- R2 API token：https://developers.cloudflare.com/r2/api/tokens/
- Discord OAuth2：https://docs.discord.com/developers/topics/oauth2
- DigitalOcean 可用區域：https://docs.digitalocean.com/docs/platform/availability-matrix
- DigitalOcean 價格：https://www.digitalocean.com/pricing/droplets
- Hetzner 新加坡：https://www.hetzner.com/cloud-singapore/
