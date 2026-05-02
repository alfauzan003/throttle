#!/usr/bin/env bash
set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
  echo "must run as root" >&2
  exit 1
fi

if ! command -v lsb_release >/dev/null; then
  apt-get update
  apt-get install -y lsb-release
fi

apt-get update
apt-get upgrade -y

if ! command -v docker >/dev/null; then
  apt-get install -y ca-certificates curl
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $(lsb_release -cs) stable" > /etc/apt/sources.list.d/docker.list
  apt-get update
  apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  systemctl enable --now docker
fi

if ! id throttle >/dev/null 2>&1; then
  useradd --system --create-home --shell /usr/sbin/nologin throttle
  usermod -aG docker throttle
fi

apt-get install -y ufw fail2ban rsync
ufw --force reset
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp
ufw allow 80/tcp
ufw --force enable
systemctl enable --now fail2ban

install -d -o throttle -g throttle -m 0755 /var/lib/throttle
install -d -o throttle -g throttle -m 0755 /var/lib/throttle/config
install -d -o throttle -g throttle -m 0755 /var/lib/throttle/migrations
install -d -o throttle -g throttle -m 0755 /var/lib/throttle/deploy

echo "bootstrap complete."
