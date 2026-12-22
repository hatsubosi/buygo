#!/bin/bash
# Copies the images back from the backup bucket into this host's own storage,
# for example on a new host: after deploy.sh, before or after restore.sh. Images
# that are already here stay as they are. Run it again if it breaks off.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh

if ! own_storage; then
  echo "This site does not keep its images itself (BUYGO_S3_ENDPOINT): nothing to do." >&2
  exit 1
fi
ops_lock 3600
copy_images backup here
echo "The images are back."
