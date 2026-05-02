#!/usr/bin/env bash
set -euo pipefail

: "${THROTTLE_HOST:?THROTTLE_HOST not set (example: user@server)}"
TAG="${IMAGE_TAG:-$(git rev-parse --short HEAD)}"

echo "==> building images with tag ${TAG}"
docker build -f deploy/Dockerfile.limiter -t "throttle/limiter:${TAG}" .
docker build -f deploy/Dockerfile.gateway -t "throttle/gateway:${TAG}" .
docker build -f deploy/Dockerfile.dashboard -t "throttle/dashboard:${TAG}" .

for svc in limiter gateway dashboard; do
  docker tag "throttle/${svc}:${TAG}" "throttle/${svc}:latest"
done

tmp_tar="$(mktemp -t throttle-images.XXXXXX.tar)"
docker save -o "${tmp_tar}" throttle/limiter:latest throttle/gateway:latest throttle/dashboard:latest

echo "==> shipping images"
scp "${tmp_tar}" "${THROTTLE_HOST}:/tmp/throttle-images.tar"

echo "==> syncing runtime files"
rsync -avz --delete config/ "${THROTTLE_HOST}:/var/lib/throttle/config/"
rsync -avz --delete migrations/ "${THROTTLE_HOST}:/var/lib/throttle/migrations/"
rsync -avz --delete deploy/ "${THROTTLE_HOST}:/var/lib/throttle/deploy/"

echo "==> loading and restarting remotely"
ssh "${THROTTLE_HOST}" bash -se <<'REMOTE'
set -euo pipefail
docker load -i /tmp/throttle-images.tar
rm -f /tmp/throttle-images.tar

cd /var/lib/throttle/deploy
if [[ ! -f .env ]]; then
  echo "missing /var/lib/throttle/deploy/.env" >&2
  exit 1
fi

docker compose --env-file .env -f docker-compose.prod.yml up -d
docker compose --env-file .env -f docker-compose.prod.yml ps
REMOTE

rm -f "${tmp_tar}"
echo "==> deploy complete"
