#!/usr/bin/env bash
# Builds EasyDNS and installs it on a development host over SSH.
# Usage: scripts/dev-deploy.sh [--no-web-build [--allow-stale-web]] user@host [ssh-key]
#   The web GUI (web/dist, embedded in easydns-api) is built first
#   (npm run build; npm ci when web/node_modules is missing); skipped while
#   there is no web app (no web/package.json).
#   --no-web-build     use web/dist as it is; refused when it is missing or
#                      older than a web source file (a stale web/dist once
#                      shipped a blank GUI)
#   --allow-stale-web  with --no-web-build: ship web/dist even then
# The remote user needs sudo. Development only: not the product installer
# (run packaging/install.sh once on the host first: it installs MariaDB,
# BIND and the monitoring stack, which this script does not).
set -euo pipefail
usage="usage: dev-deploy.sh [--no-web-build [--allow-stale-web]] user@host [ssh-key]"
build_web=1 allow_stale=0
while [ $# -gt 0 ]; do
	case $1 in
	--no-web-build) build_web=0 ;;
	--allow-stale-web) allow_stale=1 ;;
	--help | -h) echo "$usage"; exit 0 ;;
	-*) echo "dev-deploy.sh: unknown option $1" >&2; echo "$usage" >&2; exit 2 ;;
	*) break ;;
	esac
	shift
done
target=${1:?$usage}
key=${2:-}
ssh_opts=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new)
[ -n "$key" ] && ssh_opts+=(-i "$key")
cd "$(dirname "$0")/.."
if [ ! -f web/package.json ]; then
	echo "dev-deploy.sh: no web app yet (web/package.json is missing): web build skipped" >&2
elif [ "$build_web" = 1 ]; then
	echo "building the web GUI (web/dist)" >&2
	(cd web && { [ -d node_modules ] || npm ci --no-audit --no-fund >/dev/null; } && npm run build >/dev/null)
else
	# The GUI's inputs: anything newer than the built index.html makes it stale.
	stale=""
	if [ ! -f web/dist/index.html ]; then
		stale="web/dist/index.html is missing"
	else
		newer=$(find web/src web/public web/index.html web/package.json web/package-lock.json web/vite.config.ts \
			web/tsconfig.json web/docs-meta-plugin.ts -type f -newer web/dist/index.html -print -quit 2>/dev/null || true)
		[ -n "$newer" ] && stale="web/dist is older than $newer"
	fi
	if [ -n "$stale" ]; then
		if [ "$allow_stale" = 1 ]; then
			echo "dev-deploy.sh: warning: $stale; shipping it anyway (--allow-stale-web)" >&2
		else
			echo "dev-deploy.sh: $stale. Run without --no-web-build (or npm run build in web/), or add --allow-stale-web" >&2
			exit 1
		fi
	fi
fi
make go >/dev/null
stage=$(mktemp -d); out=$(mktemp -d)
trap 'rm -rf "$stage" "$out"' EXIT
cp bin/easydns-api bin/easydns-agent bin/easydnsctl packaging/frr/install-frr.sh packaging/bind/install-bind.sh packaging/coredump/setup-coredump.sh "$stage/"
cp packaging/systemd/*.service packaging/etc/easydns.yaml packaging/sql/bootstrap.sql "$stage/"
tar -C "$stage" -czf "$out/bundle.tgz" .
scp "${ssh_opts[@]}" -q "$out/bundle.tgz" "$target:/tmp/easydns-bundle.tgz"
ssh "${ssh_opts[@]}" "$target" 'bash -s' <<'REMOTE'
set -euo pipefail
d=$(mktemp -d); tar -C "$d" -xzf /tmp/easydns-bundle.tgz; rm -f /tmp/easydns-bundle.tgz
sudo install -m 0755 "$d"/easydns-api "$d"/easydns-agent "$d"/easydnsctl /usr/bin/
sudo install -m 0644 "$d"/easydns-api.service "$d"/easydns-agent.service "$d"/easydns-net-guard.service "$d"/easydns-firewall.service /etc/systemd/system/
getent group easydns >/dev/null || sudo groupadd --system easydns
getent passwd easydns >/dev/null || sudo useradd --system --gid easydns --home-dir /var/lib/easydns --shell /usr/sbin/nologin easydns
sudo install -d -m 0750 -o root -g easydns /etc/easydns
sudo install -d -m 0700 /etc/easydns/credentials
sudo test -f /etc/easydns/easydns.yaml || sudo install -m 0640 -g easydns "$d"/easydns.yaml /etc/easydns/
if ! sudo test -f /etc/easydns/credentials/easydns-kek.cred; then
  printf %s "$(/usr/bin/easydnsctl kek generate)" | sudo systemd-creds encrypt --name=easydns-kek - /etc/easydns/credentials/easydns-kek.cred
fi
sudo chmod 600 /etc/easydns/credentials/easydns-kek.cred
sudo mariadb < "$d"/bootstrap.sql
sudo bash "$d"/setup-coredump.sh
sudo bash "$d"/install-frr.sh
sudo bash "$d"/install-bind.sh
rm -rf "$d"
sudo systemctl daemon-reload
sudo systemctl enable easydns-net-guard.service easydns-firewall.service
sudo systemctl enable --now easydns-agent.service
sudo systemctl restart easydns-agent.service
sudo systemctl enable easydns-api.service
sudo systemctl restart easydns-api.service
sleep 2
systemctl --no-pager --lines=0 status easydns-agent.service easydns-api.service | grep -E 'Loaded|Active'
REMOTE
