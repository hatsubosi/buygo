#!/bin/bash
# Removes what up.sh made, and nothing else.
P=buygo-rehearsal
docker rm -f -v "$P-cloudflare" "$P-host" "$P-storage" "$P-registry"
docker volume rm "$P-home" "$P-log"
docker network rm "$P"
