#!/bin/bash
# Builds a production host on this machine to rehearse on, and deploys this
# working tree to it (tagged with HEAD's hash): AlmaLinux with systemd in a
# container, set up as launch-checklist.md says, with stand-ins for the
# registry, for R2 and for Cloudflare.
#
#   deploy/rehearsal/up.sh cloudflare|direct [own-storage]
#   deploy/rehearsal/down.sh
#
# own-storage keeps the images on the host (README.md, 自己存圖片); the stand-in
# for R2 then only takes the backups.
#
# Afterwards https://buygo.localhost answers on this machine (ports 80 and 443
# must be free), through the stand-in for Cloudflare or straight from the host,
# and so does https://other.localhost, a second site behind the same Caddy.
# In cloudflare mode the stand-in also serves the lists of addresses that the
# host's weekly job fetches (cloudflare-ips-update.sh), from /srv/source in
# its container.
set -euo pipefail
MODE="${1:-}"
STORAGE="${2:-r2}"
usage() {
  echo "usage: deploy/rehearsal/up.sh cloudflare|direct [own-storage]" >&2
  exit 2
}
case "$STORAGE" in r2 | own-storage) ;; *) usage ;; esac
case "$MODE" in
  cloudflare) ports=() ;;
  direct) ports=(-p 127.0.0.1:80:80 -p 127.0.0.1:443:443) ;;
  *) usage ;;
esac
cd "$(dirname "$0")/../.."
P=buygo-rehearsal
# A documentation range: the host's job refuses a list with a private range,
# and the stand-in for Cloudflare has an address in it.
NET=198.51.100
TAG="$(git rev-parse HEAD)"
PUSH=localhost:5055/hatsubosi

# The web image carries the host's scripts (proxy.Dockerfile), and with them
# the list of Cloudflare's addresses: here the stand-in's, and IPv6 ones that
# no visitor here has. So it is built from a copy of deploy/ with that list.
stage="$(mktemp -d "${TMPDIR:-/tmp}/buygo-rehearsal.XXXXXX")"
trap 'rm -rf "$stage"' EXIT
COPYFILE_DISABLE=1 tar -cf - -C deploy --exclude .env . | tar -xf - -C "$stage"
{ echo "$NET.30/32"; grep : deploy/cloudflare-ips.txt | grep -v '^#'; } >"$stage/cloudflare-ips.txt"

docker network create --subnet "$NET.0/24" "$P" >/dev/null
docker run -d --name "$P-registry" --network "$P" --network-alias registry.internal \
  -p 127.0.0.1:5055:5000 docker.io/library/registry:3 >/dev/null
docker build -q -t "$PUSH/buygo-api:$TAG" api
docker build -q -t "$PUSH/buygo-web:$TAG" -f deploy/proxy.Dockerfile \
  --build-context apidocs=docs/api --build-context deploy="$stage" web
# The digest the registry reports for a push, as the Images workflow reads it
# from `docker push`: the host is asked to deploy exactly these images.
push_digest() {
  local out
  out="$(docker push "$1")" || return 1
  sed -n 's/^.*digest: \(sha256:[0-9a-f]\{64\}\) size: .*$/\1/p' <<<"$out" | tail -n 1
}
API_DIGEST="$(push_digest "$PUSH/buygo-api:$TAG")"
WEB_DIGEST="$(push_digest "$PUSH/buygo-web:$TAG")"
for digest in "$API_DIGEST" "$WEB_DIGEST"; do
  [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || { echo "no digest from docker push: '$digest'" >&2; exit 1; }
done
echo "pushed buygo-api $API_DIGEST, buygo-web $WEB_DIGEST"

key="$(openssl rand -hex 16)"
secret="$(openssl rand -hex 16)"
docker run -d --name "$P-storage" --network "$P" --network-alias storage.internal \
  -e AWS_ACCESS_KEY_ID="$key" -e AWS_SECRET_ACCESS_KEY="$secret" \
  chrislusf/seaweedfs:4.58 mini -dir=/data -s3.port=8333 >/dev/null

docker run -d --name "$P-host" --hostname buygo-host --privileged --cgroupns=private \
  --network "$P" --ip "$NET.20" --network-alias host --tmpfs /run --tmpfs /tmp \
  ${ports[@]+"${ports[@]}"} \
  -v "$P-home:/home" -v "$P-log:/var/log" almalinux/10-init >/dev/null
if [ "$MODE" = cloudflare ]; then
  docker run -d --name "$P-cloudflare" --network "$P" --ip "$NET.30" --network-alias cloudflare-ips.internal \
    -p 127.0.0.1:80:80 -p 127.0.0.1:443:443 \
    -v "$PWD/deploy/rehearsal/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2.11-alpine >/dev/null
fi

host() { docker exec -i "$P-host" "$@"; }
# The owner's way in as deploy (launch-checklist.md): from the administrator.
as_deploy() { host sudo -iu deploy "$@"; }

# Until systemd answers; `degraded` (a unit that cannot run here) is fine.
for _ in $(seq 1 30); do
  case "$(host systemctl is-system-running 2>/dev/null)" in running | degraded) break ;; esac
  sleep 1
done
# What a real machine has and this image lacks: a login manager and an SSH client.
host bash -c 'systemctl unmask systemd-logind dbus-org.freedesktop.login1 && systemctl daemon-reload && systemctl start systemd-logind' 2>/dev/null
host dnf -yq install openssh-clients openssh-server sudo openssl curl procps-ng >/dev/null 2>&1

# The administrator's part of the checklist.
host dnf -yq install podman firewalld cronie >/dev/null 2>&1
host systemctl -q enable --now sshd firewalld crond
host mkdir -p /var/log/journal
host systemd-tmpfiles --create --prefix /var/log/journal
host systemctl restart systemd-journald
host journalctl -q --flush
host useradd -m deploy
host loginctl enable-linger deploy
host install -d -o deploy -g deploy /opt/buygo /opt/buygo/deploy
# The checklist's memory steps that can run in a container: deploy's systemd
# has the memory controller, and systemd-oomd is not running. The swap file is
# left out: swap in here would be the whole Docker machine's.
uid="$(host id -u deploy)"
for _ in $(seq 1 30); do
  host test -e "/sys/fs/cgroup/user.slice/user-$uid.slice/user@$uid.service/cgroup.controllers" && break
  sleep 1
done
controllers="$(host cat "/sys/fs/cgroup/user.slice/user-$uid.slice/user@$uid.service/cgroup.controllers")"
echo "deploy's cgroup controllers: $controllers"
case " $controllers " in *" memory "*) ;; *) exit 1 ;; esac
if host systemctl -q is-active systemd-oomd; then
  echo "systemd-oomd is running" >&2
  exit 1
fi
host tee /root/ci-entry.sh <deploy/ci-entry.sh >/dev/null
host install -m 755 -o root -g root /root/ci-entry.sh /opt/buygo/deploy/ci-entry.sh
# The key that stands in for the one in GitHub: it can only deploy.
host ssh-keygen -q -t ed25519 -N '' -f /root/deploy-key
host install -d -m 700 -o deploy -g deploy /home/deploy/.ssh
host bash -c "sed 's|^|restrict,command=\"/opt/buygo/deploy/ci-entry.sh\" |' /root/deploy-key.pub >/root/authorized_keys"
host install -m 600 -o deploy -g deploy /root/authorized_keys /home/deploy/.ssh/authorized_keys
# root's scripts and the host's list of Cloudflare's addresses; the firewall;
# the weekly job that keeps the list current.
host install -d -m 755 /usr/local/lib/buygo /etc/buygo
for file in firewall.sh cloudflare-ips-update.sh cloudflare-ips-check.py; do
  host tee "/root/$file" <"deploy/$file" >/dev/null
  host install -m 755 -o root -g root "/root/$file" /usr/local/lib/buygo/
done
host tee /root/cloudflare-ips.txt <"$stage/cloudflare-ips.txt" >/dev/null
host install -m 644 -o root -g root /root/cloudflare-ips.txt /etc/buygo/
host /usr/local/lib/buygo/firewall.sh "$MODE" >/dev/null
for file in buygo-cloudflare-ips.service buygo-cloudflare-ips.timer; do
  host tee "/root/$file" <"deploy/systemd/$file" >/dev/null
  host install -m 644 -o root -g root "/root/$file" /etc/systemd/system/
done
host systemctl daemon-reload
host systemctl -q enable --now buygo-cloudflare-ips.timer
if [ "$MODE" = cloudflare ]; then
  # The job fetches from the stand-in, which serves the same list as the
  # host's, and checks its certificate against the stand-in's own authority.
  deploy/rehearsal/source.sh "$stage/cloudflare-ips.txt"
  docker exec "$P-cloudflare" sh -c 'for _ in $(seq 1 30); do [ -s /data/caddy/pki/authorities/local/root.crt ] && break; sleep 1; done
    cat /data/caddy/pki/authorities/local/root.crt' | host tee /root/source.crt >/dev/null
  host install -m 644 -o root -g root /root/source.crt /etc/buygo/cloudflare-ips-source.crt
  printf '%s\n' V4=https://cloudflare-ips.internal/ips-v4 V6=https://cloudflare-ips.internal/ips-v6 \
    API=https://cloudflare-ips.internal/client/v4/ips CACERT=/etc/buygo/cloudflare-ips-source.crt |
    host tee /root/source >/dev/null
  host install -m 644 -o root -g root /root/source /etc/buygo/cloudflare-ips-source
fi
# The registry here speaks plain HTTP.
printf '[[registry]]\nlocation = "registry.internal:5000"\ninsecure = true\n' |
  host tee /etc/containers/registries.conf.d/rehearsal.conf >/dev/null

# The settings, put in place by the administrator.
{
  sed -e "s|^BUYGO_SITE_ORIGIN=.*|BUYGO_SITE_ORIGIN=https://buygo.localhost|" \
  -e "s|^BUYGO_CONTACT_URL=.*|BUYGO_CONTACT_URL=https://example.com/contact|" \
  -e "s|^BUYGO_COOKIE_KEY=.*|BUYGO_COOKIE_KEY=$(openssl rand -base64 32)|" \
  -e "s|^DB_PASSWORD=.*|DB_PASSWORD=$(openssl rand -hex 24)|" \
  -e "s|^BUYGO_S3_ENDPOINT=.*|BUYGO_S3_ENDPOINT=http://storage.internal:8333|" \
  -e "s|^BUYGO_S3_BUCKET=.*|BUYGO_S3_BUCKET=images|" \
  -e "s|^BUYGO_IMAGE_PUBLIC_BASE_URL=.*|BUYGO_IMAGE_PUBLIC_BASE_URL=https://img.buygo.localhost|" \
  -e "s|^BUYGO_BACKUP_S3_BUCKET=.*|BUYGO_BACKUP_S3_BUCKET=backups|" \
  -e "s|^\(BUYGO_[A-Z0-9_]*ACCESS_KEY_ID\)=.*|\1=$key|" \
  -e "s|^\(BUYGO_[A-Z0-9_]*SECRET_ACCESS_KEY\)=.*|\1=$secret|" \
  -e "s|^\(BUYGO_[A-Z]*_CLIENT_[A-Z]*\)=.*|\1=rehearsal|" \
  deploy/.env.production.example
  echo "BUYGO_IMAGE_REGISTRY=registry.internal:5000/hatsubosi"
  # The last line of a name counts.
  if [ "$STORAGE" = own-storage ]; then
    echo "BUYGO_S3_ENDPOINT=http://storage:8333"
    echo "BUYGO_IMAGE_PUBLIC_BASE_URL=https://buygo.localhost/images"
    echo "BUYGO_BACKUP_S3_ENDPOINT=http://storage.internal:8333"
  fi
} | host tee /root/env >/dev/null
host install -m 600 -o deploy -g deploy /root/env /opt/buygo/deploy/.env
host rm /root/env
for bucket in images backups; do
  docker run --rm --network "$P" -e AWS_ACCESS_KEY_ID="$key" -e AWS_SECRET_ACCESS_KEY="$secret" \
    -e AWS_DEFAULT_REGION=us-east-1 -e AWS_ENDPOINT_URL=http://storage.internal:8333 \
    amazon/aws-cli:2.44.2 s3 mb "s3://$bucket"
done

# No certificate authority reaches this host: Caddy signs its own certificate.
# Let it make its authority now, so that the check in deploy.sh can trust it.
as_deploy bash -s <<'EOF' | host tee /etc/pki/ca-trust/source/anchors/rehearsal.crt >/dev/null
podman run --rm -v buygo-caddy-data:/data docker.io/library/caddy:2.11-alpine \
  timeout 5 caddy reverse-proxy --internal-certs --from https://buygo.localhost --to :1 >/dev/null 2>&1 || true
podman run --rm -v buygo-caddy-data:/data docker.io/library/caddy:2.11-alpine \
  cat /data/caddy/pki/authorities/local/root.crt
EOF
host update-ca-trust

# A second site behind the same Caddy (README.md, 同一個 Caddy 上的其他網站):
# https://other.localhost, from a throwaway web server on the host.
as_deploy bash -c 'mkdir -p ~/other-site /opt/buygo/sites && echo "other site" >~/other-site/index.html'
as_deploy systemd-run --user -q --unit=other-site python3 -m http.server 9090 --directory /home/deploy/other-site
as_deploy tee /opt/buygo/sites/other.caddy >/dev/null <<'EOF'
# Another domain, to a service on this host that listens on port 9090.
other.localhost {
	reverse_proxy host.containers.internal:9090
	handle_errors {
		import log_server_errors
	}
}
EOF

# As deploy.yml does it: the hash and the digests of the images CI pushed.
send() { host ssh -n -i /root/deploy-key -o StrictHostKeyChecking=no -o LogLevel=ERROR deploy@localhost "$1"; }
send "deploy $TAG $WEB_DIGEST $API_DIGEST"

# The digests are what the host runs. A request without them is refused, and
# a tag that was pushed again after CI built it stops the deployment with
# nothing changed: the web image's tag is moved to another image, the same
# request is sent, and the site stays on the version it was.
status=0
out="$(send "deploy $TAG" 2>&1)" || status=$?
echo "a request without digests: exit $status: $out"
[ "$status" = 2 ] && [[ "$out" == *"has no image digests"* ]] || exit 1
printf 'FROM %s/buygo-web:%s\nLABEL rehearsal=moved-tag\n' "$PUSH" "$TAG" | docker build -q -t "$PUSH/buygo-web:moved" - >/dev/null
docker tag "$PUSH/buygo-web:$TAG" "$PUSH/buygo-web:kept"
docker tag "$PUSH/buygo-web:moved" "$PUSH/buygo-web:$TAG"
moved="$(push_digest "$PUSH/buygo-web:$TAG")"
[ "$moved" != "$WEB_DIGEST" ] || exit 1
status=0
out="$(send "deploy $TAG $WEB_DIGEST $API_DIGEST" 2>&1)" || status=$?
echo "a moved tag: exit $status"
printf '%s\n' "$out" | tail -n 3
[ "$status" = 1 ] && [[ "$out" == *"the tag registry.internal:5000/hatsubosi/buygo-web:$TAG is $moved in the registry, not $WEB_DIGEST"* ]] || exit 1
# The tag back where CI left it, and the deployment again: the same digests.
docker tag "$PUSH/buygo-web:kept" "$PUSH/buygo-web:$TAG"
[ "$(push_digest "$PUSH/buygo-web:$TAG")" = "$WEB_DIGEST" ] || exit 1
send "deploy $TAG $WEB_DIGEST $API_DIGEST"
# Going back by hand, as the host's README says: no digests in the command,
# the ones deployed.log holds for that hash are used.
back="$(as_deploy /opt/buygo/deploy/deploy.sh "$TAG" 2>&1)"
printf '%s\n' "$back" | tail -n 4
as_deploy grep -qF "$TAG digests web=$WEB_DIGEST api=$API_DIGEST" /opt/buygo/deploy/deployed.log || exit 1
[[ "$back" != *"NOTE: deployed.log has no image digests"* ]] || exit 1

# The checklist's check of .env without deploying: "settings ok", and nothing left behind.
check="$(as_deploy /opt/buygo/deploy/check-settings.sh)"
echo "$check"
case "$check" in
  "settings ok"*) ;;
  *) exit 1 ;;
esac
[ -z "$(as_deploy bash -c 'ls -A /tmp | grep buygo-check-settings || true')" ] || exit 1

# The checklist's confirmation of the memory limits and the database's settings.
limits="$(as_deploy podman inspect --format '{{.Name}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}}' buygo-api buygo-web buygo-db)"
echo "$limits"
[ "$limits" = "$(printf '%s\n' 'buygo-api 805306368 805306368' 'buygo-web 134217728 134217728' 'buygo-db 0 0')" ] || exit 1
if [ "$STORAGE" = own-storage ]; then
  storage="$(as_deploy podman inspect --format '{{.Name}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}}' buygo-storage)"
  echo "$storage"
  [ "$storage" = 'buygo-storage 268435456 268435456' ] || exit 1
fi
settings="$(as_deploy bash -s <<'EOF' | xargs
podman exec buygo-db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "SHOW max_connections" -c "SHOW shared_buffers"'
EOF
)"
echo "max_connections, shared_buffers: $settings"
[ "$settings" = "40 128MB" ] || exit 1

# The checklist's confirmation of the weekly job: unchanged (skipped in direct
# mode).
host systemctl start buygo-cloudflare-ips.service || true
line="$(host journalctl -t buygo-cloudflare-ips -n 1 -o cat --no-pager)"
echo "buygo-cloudflare-ips: $line"
case "$line" in
  unchanged* | skipped*) ;;
  *) exit 1 ;;
esac

# The checklist's first backup (section 9), then its confirmation of the whole
# host: status.sh says "all ok". Without that backup it would say ATTENTION
# about the backup, as it does on a real host's first day (README.md,
# 備份與還原). The host cannot reach its own public name, so the site check
# goes to Caddy on this machine; and Caddy's own authority signs certificates
# that last 12 hours, so no number of days is asked of them.
as_deploy bash -c '/opt/buygo/deploy/backup.sh >>/opt/buygo/deploy/backup.log 2>&1'
status=0
report="$(as_deploy env BUYGO_STATUS_CONNECT_TO=127.0.0.1:8443 BUYGO_STATUS_MIN_CERT_DAYS=0 /opt/buygo/deploy/status.sh)" || status=$?
echo "$report"
[ "$status" = 0 ] && [ "$(printf '%s\n' "$report" | tail -n 1)" = "all ok" ] || exit 1

# The second site with its service stopped: 502, in Caddy's log at error level.
as_deploy systemctl --user stop other-site
code="$(host curl -s -o /dev/null -w '%{http_code}' --max-time 10 --connect-to ::127.0.0.1:8443 https://other.localhost/)" || true
echo "other.localhost without its service: $code"
[ "$code" = 502 ] || exit 1
logged=""
for _ in $(seq 1 10); do
  log="$(host journalctl -q -o cat --no-pager _SYSTEMD_USER_UNIT=buygo-web.service)"
  if grep -q '"level":"error".*"host":"other.localhost".*"status":502' <<<"$log"; then
    logged=yes
    break
  fi
  sleep 1
done
[ "$logged" = yes ] || { echo "the 502 of other.localhost is not in buygo-web's log" >&2; exit 1; }
as_deploy systemd-run --user -q --unit=other-site python3 -m http.server 9090 --directory /home/deploy/other-site

# The picture clean-up (README.md, 清掉沒人用的圖片).
prune() { # [arguments]: runs prune-images.sh; its output in $out, its exit status in $status
  status=0
  out="$(as_deploy /opt/buygo/deploy/prune-images.sh "$@" 2>&1)" || status=$?
  echo "prune-images.sh $*: exit $status"
  printf '%s\n' "$out"
}
prune_line() { as_deploy tail -n 1 /opt/buygo/deploy/prune.log; }
hold() { as_deploy cat /opt/buygo/deploy/prune-hold; }
# The database is empty, so it references no picture: the command refuses.
prune
[ "$status" = 1 ] && [[ "$out" == *"the database references no picture at all"* ]] || exit 1
[[ "$(prune_line)" == *" report exit 1: "*"references no picture at all"* ]] || exit 1
# A table with one picture's key in it is a reference; and a backup that holds it.
as_deploy podman exec -i buygo-db psql -U buygo -d buygo -qAt -v ON_ERROR_STOP=1 <<'EOF'
CREATE TABLE rehearsal_picture (key text);
INSERT INTO rehearsal_picture VALUES ('cover/11111111-1111-4111-8111-111111111111/22222222-2222-4222-8222-222222222222.webp');
EOF
as_deploy bash -c '/opt/buygo/deploy/backup.sh >>/opt/buygo/deploy/backup.log 2>&1'
prune
[ "$status" = 0 ] || exit 1
[[ "$(prune_line)" == *" report exit 0: "* ]] || exit 1
prune --apply
[ "$status" = 0 ] && [[ "$out" == *"expire ran"* ]] || exit 1
[[ "$(prune_line)" == *" apply exit 0: "* ]] || exit 1
# A restore leaves a hold; an --apply that fails (the API is stopped) keeps it,
# the first that succeeds records its time, and nothing is deleted meanwhile.
# An unsent notification in the backup must not be sent after the restore.
as_deploy podman exec -i buygo-db psql -U buygo -d buygo -qAt -v ON_ERROR_STOP=1 <<'EOF'
INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
VALUES (gen_random_uuid(), 'payment_confirmed', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), now(), now() + interval '1 day');
EOF
as_deploy bash -s <<'EOF'
umask 077
podman exec buygo-db sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom' >~/rehearsal.dump
EOF
printf 'RESTORE\n' | as_deploy /opt/buygo/deploy/restore.sh /home/deploy/rehearsal.dump
[ "$(as_deploy podman exec -i buygo-db psql -U buygo -d buygo -qAt -c "SELECT outcome FROM notifications")" = skipped ] || exit 1
echo "prune-hold: $(hold)"
[[ "$(hold)" == "pending "* ]] || exit 1
prune --apply
[ "$status" != 0 ] || exit 1
[[ "$(hold)" == "pending "* ]] || exit 1
as_deploy /opt/buygo/deploy/deploy.sh "$TAG" | tail -n 3
prune --apply
[ "$status" = 0 ] && [[ "$out" == *"Nothing will be deleted from trash/ this time: the database was restored"* ]] || exit 1
[[ "$(hold)" == "applied "* ]] || exit 1
echo "prune-hold: $(hold)"
prune --apply
[[ "$out" == *"is not more than 15 days after"* && "$out" == *"expire did not run"* ]] || exit 1
as_deploy bash -c 'rm ~/rehearsal.dump /opt/buygo/deploy/before-restore-*.dump'
status=0
report="$(as_deploy env BUYGO_STATUS_CONNECT_TO=127.0.0.1:8443 BUYGO_STATUS_MIN_CERT_DAYS=0 /opt/buygo/deploy/status.sh)" || status=$?
echo "$report"
[ "$status" = 0 ] && [ "$(printf '%s\n' "$report" | tail -n 1)" = "all ok" ] || exit 1
echo "up.sh: all ok"
