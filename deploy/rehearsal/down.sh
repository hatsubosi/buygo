#!/bin/bash
# Removes what up.sh made, and nothing else:
#
#   deploy/rehearsal/down.sh            the containers, their volumes, the network
#   deploy/rehearsal/down.sh --images   and also the images up.sh built and pushed
#                                       on this machine (localhost:5055/hatsubosi/*)
#
# Without --images the built images stay (the next up.sh reuses their layers,
# which is faster); second-host.sh calls it that way between its two hosts. The
# public images that were pulled (almalinux, registry, seaweedfs, caddy,
# aws-cli) stay either way: they are Docker's cache.
set -uo pipefail
P=buygo-rehearsal
if [ "$#" -gt 1 ]; then
  echo "usage: deploy/rehearsal/down.sh [--images]" >&2
  exit 2
fi
case "${1:-}" in
  "" | --images) ;;
  *)
    echo "usage: deploy/rehearsal/down.sh [--images]" >&2
    exit 2
    ;;
esac
docker rm -f -v "$P-cloudflare" "$P-host" "$P-storage" "$P-registry"
docker volume rm "$P-home" "$P-log"
docker network rm "$P"
if [ "${1:-}" = --images ]; then
  images=()
  while IFS= read -r image; do images+=("$image"); done < <(docker images --format '{{.Repository}}:{{.Tag}}' | grep '^localhost:5055/hatsubosi/' || true)
  if [ "${#images[@]}" -gt 0 ]; then docker rmi "${images[@]}"; fi
fi
