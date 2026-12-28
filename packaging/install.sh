#!/usr/bin/env bash
# EasyDNS installer.
#
# Installs and bootstraps the whole appliance on a fresh Ubuntu 26.04 host:
#   - BIND 9 (named, its checkers and dig; stopped and disabled until the
#     first DNS deployment writes its configuration);
#   - the host services it relies on: MariaDB, chrony, nftables and FRR;
#   - the monitoring stack: Prometheus, the node, BIND and FRR exporters and
#     Grafana;
#   - EasyDNS itself: the API and web UI, the privileged agent, the network
#     guard and the firewall unit.
# Then it prints the web UI's address and the one-time setup token. Everything
# else (the DNS service, its listeners and zones) is done in the web UI's DNS setup wizard.
#
# Run it from the extracted release directory:
#   sudo ./install.sh [--listen ADDRESS] [--port PORT] [--yes] [--answers FILE]
#                     [--upgrade] [--offline] [--job ID]
#
# Unattended (cloud-init): --answers FILE reads a JSON answer file (the address,
# the host name, a preseeded setup token hash, the owner preseed for claim at
# birth; see packaging/answers.sh and docs/guides/unattended-install.md), so the
# node comes up with no shell and EasyManager finishes the setup by API.
#
# Upgrade from a pushed release (EasyManager, POST /system/upgrade; the node's
# root agent runs exactly this):
#   sudo ./install.sh --yes --upgrade --offline --job ID
# --upgrade refuses a host with no EasyDNS on it and never prompts;
# --offline fetches nothing from the internet (the third-party Grafana
# repository is not touched when Grafana is installed; Ubuntu's own archive may
# still be asked for a package that is missing); --job ID prints
# "EASYJOB progress=N step=..." lines the agent turns into the job's progress.
# Over SSH this is still the break-glass way: extract the tarball and run it.
#
# Running it again upgrades EasyDNS in place: configuration, the database,
# the encryption key and the deployed DNS configuration are kept. Only the
# EasyDNS API and agent restart; a running named is not touched. On a node of
# an HA pair the pair is in maintenance mode for the upgrade (roles frozen),
# and the HA controller restarts only when its binary or unit changed.
#
# OS updates: Ubuntu keeps installing security updates by itself, but the
# installer makes needrestart list instead of restart and stops unattended-
# upgrades from rebooting. The operator restarts services (System > Host).
set -euo pipefail

# apt_update [apt-get update args]: DPkg::Lock::Timeout covers only the dpkg
# lock, not the apt lists lock, so another apt (the apt-daily timer) updating
# at the same moment fails "apt-get update" at once. Wait for it (10 s steps,
# up to 15 minutes); any other failure fails at once.
# shellcheck disable=SC2120
apt_update() {
	local out rc=0 waited=0 step="${APT_LOCK_WAIT:-10}" pid
	while :; do
		rc=0
		out=$(apt-get -q -o DPkg::Lock::Timeout=900 update "$@" 2>&1) || rc=$?
		[ -z "$out" ] || printf '%s\n' "$out"
		[ "$rc" -ne 0 ] || return 0
		printf '%s' "$out" | grep -Eq 'Could not get lock|Unable to lock' || return "$rc"
		[ "$waited" -lt 900 ] || return "$rc"
		pid=$(printf '%s' "$out" | sed -n 's/.*held by process \([0-9][0-9]*\).*/\1/p' | head -n 1)
		echo "waiting for another apt process (${pid:+pid $pid: $(ps -o args= -p "$pid" 2>/dev/null || true)})" >&2
		sleep "$step"
		waited=$((waited + step))
	done
}

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LOG=/var/log/easydns-install.log
PORT=8443
LISTEN=""
ASSUME_YES=0
FORCE_OS=0
PORT_SET=0
ANSWERS=""
KEEP_ANSWERS=0
UPGRADE=0
OFFLINE="${EASY_OFFLINE:-0}"
JOB=""

usage() {
	cat <<'EOF'
Usage: sudo ./install.sh [options]

  --listen ADDRESS     Address the web UI listens on. Default: the address of
                       the interface that holds the default route. EasyDNS
                       never listens on all addresses by default.
  --port PORT          Web UI port (default 8443).
  --yes                Don't ask for confirmation.
  --force-os           Install on a release other than Ubuntu 26.04 (unsupported).
  --answers FILE       Unattended: read the answers (JSON) from FILE (implies --yes).
                       Flags win over the file. A file with an owner preseed is
                       shredded once its contents are in place (--keep-answers: not).
  --keep-answers       Do not shred the answer file.
  --upgrade            Only upgrade an installed EasyDNS (refuse a first install); implies --yes.
  --offline            Fetch nothing from the internet: no third-party package repositories
                       (Ubuntu's archive is asked only for a package that is missing).
  --job ID             Print "EASYJOB progress=N step=TEXT" lines for the node agent (job ID).
EOF
}

while [ $# -gt 0 ]; do
	case "$1" in
	--listen) LISTEN="${2:?--listen needs an address}"; shift 2 ;;
	--port) PORT="${2:?--port needs a number}"; PORT_SET=1; shift 2 ;;
	--answers) ANSWERS="${2:?--answers needs a file}"; ASSUME_YES=1; shift 2 ;;
	--keep-answers) KEEP_ANSWERS=1; shift ;;
	--yes | -y) ASSUME_YES=1; shift ;;
	--force-os) FORCE_OS=1; shift ;;
	--upgrade) UPGRADE=1; ASSUME_YES=1; shift ;;
	--offline) OFFLINE=1; shift ;;
	--job) JOB="${2:?--job needs an id}"; shift 2 ;;
	-h | --help) usage; exit 0 ;;
	*) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
	esac
done

bold=$(tput bold 2>/dev/null || true)
reset=$(tput sgr0 2>/dev/null || true)
# step prints a heading; with --job it also prints the progress line the node
# agent parses (10 to 95 over the 12 steps of an upgrade, never past 95: the
# agent adds the health gate and the final 100).
STEPS_DONE=0
step() {
	printf '%s==>%s %s\n' "$bold" "$reset" "$*"
	echo "==> $*" >>"$LOG"
	STEPS_DONE=$((STEPS_DONE + 1))
	[ -z "$JOB" ] || printf 'EASYJOB progress=%d step=%s\n' "$((10 + STEPS_DONE * 85 / 12 > 95 ? 95 : 10 + STEPS_DONE * 85 / 12))" "$*"
}
note() { printf '    %s\n' "$*"; echo "    $*" >>"$LOG"; }
die() {
	printf 'install: %s\n' "$*" >&2
	echo "install: $*" >>"$LOG" 2>/dev/null || true
	exit 1
}
# run executes a command with its output in the log; on failure it shows the
# end of the log and stops.
run() {
	echo "+ $*" >>"$LOG"
	if ! "$@" >>"$LOG" 2>&1; then
		echo "install: '$*' failed. The end of $LOG:" >&2
		tail -n 25 "$LOG" >&2
		exit 1
	fi
}

# ---------------------------------------------------------------- pre-flight

[ "$(id -u)" -eq 0 ] || die "run as root (sudo ./install.sh)"
case "$JOB" in *[!A-Za-z0-9]*) die "--job: the id must be letters and digits" ;; esac
if [ "$UPGRADE" -eq 1 ]; then
	[ -x /usr/bin/easydns-api ] && [ -f /etc/easydns/easydns.yaml ] ||
		die "--upgrade: EasyDNS is not installed on this host (run ./install.sh without --upgrade for a first install)"
	exec </dev/null
fi
if [ "$OFFLINE" -eq 1 ]; then export EASY_OFFLINE=1; fi
: >>"$LOG" && chmod 0600 "$LOG"
echo "---- $(date -Is) easydns install $(cat "$HERE/VERSION" 2>/dev/null || echo unknown)" >>"$LOG"

for f in bin/easydns-api bin/easydns-agent bin/easydnsctl packaging/answers.sh packaging/sql/bootstrap.sql packaging/etc/easydns.yaml packaging/coredump/setup-coredump.sh packaging/frr/install-frr.sh packaging/bind/install-bind.sh; do
	[ -e "$HERE/$f" ] || die "$f is missing: run this from an extracted release (make dist builds one)"
done

# The answer file (unattended install): read and checked first, so a mistake in
# it stops the install before anything changes. Flags win over the file.
ANS_PRODUCT=easydns
ANS_SUPPORTED="listen port hostname timezone setup_token_sha256 owner_preseed release"
ANS_KEEP="$KEEP_ANSWERS"
# shellcheck source=packaging/answers.sh
. "$HERE/packaging/answers.sh"
if [ -n "$ANSWERS" ]; then
	step "Reading the answer file $ANSWERS"
	answers_load "$ANSWERS" || die "the answer file is not usable (nothing was changed)"
	[ -n "$LISTEN" ] || LISTEN="$A_LISTEN"
	if [ "$PORT_SET" -eq 0 ] && [ -n "$A_PORT" ]; then PORT="$A_PORT"; fi
	note "answers: listen=${A_LISTEN:--} port=${A_PORT:--} hostname=${A_HOSTNAME:--} timezone=${A_TIMEZONE:--} setup token hash=$([ -n "$A_TOKEN_SHA" ] && echo yes || echo no) owner preseed=$([ "$A_HAS_PRESEED" = 1 ] && echo yes || echo no)"
fi

step "Checking the host"
[ -d /run/systemd/system ] || die "systemd is not running"
. /etc/os-release
if [ "${ID:-}" != ubuntu ] || [ "${VERSION_ID:-}" != "26.04" ]; then
	[ "$FORCE_OS" -eq 1 ] || die "EasyDNS supports Ubuntu 26.04; this is ${PRETTY_NAME:-unknown} (--force-os to try anyway)"
	note "unsupported release ${PRETTY_NAME:-unknown}: continuing because of --force-os"
fi
arch=$(dpkg --print-architecture)
[ "$arch" = amd64 ] || die "EasyDNS supports amd64; this host is $arch"
mem_mb=$(awk '/^MemTotal:/ {print int($2/1024)}' /proc/meminfo)
[ "$mem_mb" -ge 3500 ] || die "at least 4 GB of memory is needed; this host has ${mem_mb} MB"
free_gb=$(df -P -BG / | awk 'NR==2 {gsub("G","",$4); print $4}')
[ "$free_gb" -ge 8 ] || die "at least 8 GB free on / is needed; there are ${free_gb} GB"
case "$PORT" in '' | *[!0-9]*) die "--port must be a number" ;; esac
note "${PRETTY_NAME}, ${arch}, ${mem_mb} MB memory, ${free_gb} GB free"

# The web UI listens on one explicit address: the one given, the one already
# configured, or the address of the interface holding the default route.
CONF=/etc/easydns/easydns.yaml
configured=""
if [ -f "$CONF" ]; then
	configured=$(sed -n 's/^[[:space:]]*listen:[[:space:]]*\([^[:space:]#]*\).*/\1/p' "$CONF" | head -n1)
fi
default_addr() {
	local fam dev a
	for fam in -4 -6; do
		dev=$(ip "$fam" -o route show default 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "dev") {print $(i + 1); exit}}')
		[ -n "$dev" ] || continue
		a=$(ip "$fam" -o addr show dev "$dev" scope global 2>/dev/null | awk '{split($4, p, "/"); print p[1]; exit}')
		[ -n "$a" ] && { echo "$a"; return; }
	done
}
if [ -n "$LISTEN" ]; then
	listen_addr="$LISTEN"
elif [ -n "$configured" ]; then
	listen_addr=""
else
	listen_addr=$(default_addr)
	[ -n "$listen_addr" ] || die "no default route to pick the web UI address from: pass --listen ADDRESS"
fi
if [ -n "$listen_addr" ]; then
	case "$listen_addr" in
	0.0.0.0 | :: | "[::]") die "listening on all addresses is not allowed; give one address" ;;
	esac
	ip -o addr show | awk '{split($4, p, "/"); print p[1]}' | grep -qxF "$listen_addr" ||
		die "$listen_addr is not an address of this host"
	case "$listen_addr" in
	*:*) listen="[$listen_addr]:$PORT" url="https://[$listen_addr]:$PORT/" ;;
	*) listen="$listen_addr:$PORT" url="https://$listen_addr:$PORT/" ;;
	esac
else
	listen="$configured"
	url="https://$configured/"
fi
note "web UI: $url"

if [ "$ASSUME_YES" -eq 0 ] && [ -t 0 ]; then
	echo
	echo "This installs BIND 9, MariaDB, FRR, chrony, nftables, Prometheus and Grafana,"
	echo "and EasyDNS, which then manages this host's DNS service, network, firewall and services."
	read -r -p "Continue? [y/N] " ok
	case "$ok" in y | Y | yes | YES) ;; *) die "cancelled" ;; esac
fi

if [ -n "$ANSWERS" ]; then
	step "Applying the answers (host name, time zone)"
	answers_apply_host || die "setting the host name or the time zone failed (see the messages above)"
fi

# ------------------------------------------------------------- HA pair

# A node of an HA pair (it has a node identity): freeze the pair's roles for
# the upgrade, through the HA controller's control socket. The mode reaches
# the peer with the next heartbeat and is lifted at the end. If the
# controller is not running there is nothing to freeze. A pair the operator
# had already put in maintenance mode stays in it: the upgrade lifts only
# the mode it set. The installer leaves a marker file when it sets the mode, so
# a rerun after an unfinished upgrade (the mode stays on, deliberately) knows
# the mode is its own and lifts it.
HA_NODE=/etc/easydns/node.yaml
HA_SOCK=/run/easydns/ha/control.sock
HA_MAINT=0
HA_MARK=/var/lib/easydns/ha-maintenance-by-install
ha_maintenance() {
	curl -sf --max-time 10 --unix-socket "$HA_SOCK" -X POST -H 'Content-Type: application/json' \
		-d "{\"on\": $1}" http://ha/maintenance >>"$LOG" 2>&1
}
# ha_in_maintenance: the pair is in maintenance mode already (the operator's).
ha_in_maintenance() {
	curl -sf --max-time 10 --unix-socket "$HA_SOCK" http://ha/status 2>>"$LOG" | grep -q '"maintenance": *true'
}
ha_note_on_exit() {
	local rc=$?
	if [ "$rc" -ne 0 ] && [ "$HA_MAINT" -eq 1 ]; then
		{
			echo "install: the HA pair is still in maintenance mode (no automatic failover)."
			echo "  Take it out when done: System > High availability, or just run the installer again."
			echo "  curl --unix-socket $HA_SOCK -X POST -d '{\"on\": false}' http://ha/maintenance"
		} | tee -a "$LOG" >&2 || true
	fi
}
trap ha_note_on_exit EXIT
if [ -f "$HA_NODE" ] && [ -S "$HA_SOCK" ]; then
	if ha_in_maintenance; then
		if [ -f "$HA_MARK" ]; then
			step "HA pair: in maintenance mode from an earlier unfinished upgrade (lifted at the end)"
			HA_MAINT=1
		else
			step "HA pair: already in maintenance mode (it stays on after the upgrade)"
		fi
	else
		# Not in maintenance: a leftover marker is stale (the operator lifted it).
		rm -f "$HA_MARK"
		step "HA pair: maintenance mode for the upgrade (roles frozen)"
		ha_maintenance true || die "the HA controller did not accept maintenance mode: fix it (journalctl -u easydns-ha) or stop easydns-ha.service first"
		HA_MAINT=1
		mkdir -p "${HA_MARK%/*}"
		echo "$(date -Is) $(cat "$HERE/VERSION" 2>/dev/null || echo unknown)" >"$HA_MARK"
	fi
fi
# The controller runs the agent binary: restart it only when that or its
# unit changes (a restart is harmless, but there is no reason for one).
ha_fingerprint() { { cat /usr/bin/easydns-agent /etc/systemd/system/easydns-ha.service 2>/dev/null || true; } | sha256sum | cut -d' ' -f1; }
HA_BEFORE=$(ha_fingerprint)

# ------------------------------------------------------------- OS update policy

# Ubuntu's automatic updates keep installing security fixes, but nothing may
# restart the appliance's services or reboot the host on its own (name
# resolution stops for every client meanwhile): needrestart only lists,
# unattended-upgrades never reboots. Done
# before any package is installed, because apt runs needrestart after each
# install. Both files are rewritten on every run (idempotent) and sit next to
# the distribution's files without editing them.
step "Setting the OS update policy (updates install, nothing restarts or reboots by itself)"
for f in packaging/etc/needrestart-easydns.conf packaging/etc/apt-easydns-os-updates; do
	[ -e "$HERE/$f" ] || die "$f is missing: run this from an extracted release (make dist builds one)"
done
run install -d -m 0755 /etc/needrestart/conf.d /etc/apt/apt.conf.d
run install -m 0644 "$HERE/packaging/etc/needrestart-easydns.conf" /etc/needrestart/conf.d/50-easydns.conf
run install -m 0644 "$HERE/packaging/etc/apt-easydns-os-updates" /etc/apt/apt.conf.d/52easydns-os-updates

# ------------------------------------------------------------------ packages

export DEBIAN_FRONTEND=noninteractive
APT=(apt-get -y -q -o DPkg::Lock::Timeout=900 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold --no-install-recommends)
# sqlite3: full backups copy Grafana's database with SQLite's online backup (ADR-0032).
# wireguard-tools: wg(8) shows the HA pair link (systemd-networkd runs it).
HOST_PKGS=(mariadb-server chrony nftables iproute2 iputils-ping traceroute mtr-tiny bind9-dnsutils ca-certificates curl gnupg tcpdump software-properties-common sqlite3 wireguard-tools)

# installed PKG: dpkg says it is installed.
# pkg_present PKG: PKG is installed, or an installed package Provides that name
# (on newer Ubuntu a name such as dnsutils is only a virtual/transitional name).
pkg_present() {
	dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -Eq '^(install|hold) ok installed$' && return 0
	dpkg-query -W -f='${Status}\t${Provides}\n' 2>/dev/null | awk -F'\t' -v want="$1" '
		$1 ~ /^(install|hold) ok installed$/ {
			n = split($2, a, /, */)
			for (i = 1; i <= n; i++) { sub(/[ \t]*\(.*$/, "", a[i]); if (a[i] == want) { found = 1; exit } }
		}
		END { exit found ? 0 : 1 }'
}
installed() { pkg_present "$1"; }
# have_pkgs PKG...: every one is installed (offline, nothing then needs the archive).
have_pkgs() { local p; for p in "$@"; do installed "$p" || return 1; done; }

step "Installing host services (MariaDB, chrony, nftables)"
if [ "$OFFLINE" -eq 1 ] && have_pkgs "${HOST_PKGS[@]}"; then
	note "offline: the host packages are installed"
else
	run apt_update
	run "${APT[@]}" install "${HOST_PKGS[@]}"
fi
run systemctl enable --now mariadb.service chrony.service

# Crashes: systemd-coredump records each one in the journal and keeps the
# cores compressed, within size caps.
step "Setting up crash recording (systemd-coredump, size caps)"
run bash "$HERE/packaging/coredump/setup-coredump.sh"

# Dynamic routing (L3 mode: OSPF advertises the DNS service /32s): FRR and
# its exporter, stopped until dynamic routing is turned on.
step "Installing FRR (L3 networking, off until set up)"
run bash "$HERE/packaging/frr/install-frr.sh"
# The DNS server itself: stopped and disabled until the first DNS deployment
# writes a configuration that named-checkconf accepts.
step "Installing BIND (off until the first DNS deployment)"
run bash "$HERE/packaging/bind/install-bind.sh"

# ------------------------------------------------------------------- EasyDNS

step "Installing EasyDNS $(cat "$HERE/VERSION" 2>/dev/null || true)"
getent group easydns >/dev/null || run groupadd --system easydns
getent passwd easydns >/dev/null ||
	run useradd --system --gid easydns --home-dir /var/lib/easydns --shell /usr/sbin/nologin easydns
run install -m 0755 "$HERE"/bin/easydns-api "$HERE"/bin/easydns-agent "$HERE"/bin/easydnsctl /usr/bin/
run install -m 0644 "$HERE"/packaging/systemd/*.service "$HERE"/packaging/systemd/*.timer /etc/systemd/system/
run install -d -m 0750 -o root -g easydns /etc/easydns
run install -d -m 0700 /etc/easydns/credentials
# The release keys a pushed release is verified against (docs/guides/upgrade.md): empty until one is put there.
run install -d -m 0755 -o root -g easydns /etc/easydns/release-keys.d
run install -d -m 0750 -o easydns -g easydns /var/lib/easydns
# Release jobs (root) once left state.json 0600; the API user must read it (EasyCore-HA v0.5.7 writes 0644).
if [ -f /var/lib/easydns/releases/state.json ]; then
	run chmod 0644 /var/lib/easydns/releases/state.json
fi
if [ -n "$ANSWERS" ]; then
	# The setup token hash and the owner preseed go where the (unprivileged) API
	# reads them; the answer file and cloud-init's copies are shredded.
	step "Leaving the preseeded setup token hash and owner preseed for the API"
	answers_install_secrets "$ANSWERS" /var/lib/easydns easydns:easydns || die "could not leave the preseeded secrets for the API"
	if [ "$KEEP_ANSWERS" -eq 1 ] && [ "$A_HAS_PRESEED" = 1 ]; then note "--keep-answers: the answer file (with the verifier) is kept: delete it yourself"; fi
fi
# HA state: root's (the controller, the agent), plus the standby render's
# request and report, which easydns-api writes (sticky: each keeps its own).
run install -d -m 1770 -o root -g easydns /var/lib/easydns/ha
if [ ! -f "$CONF" ]; then
	sed "s|^\([[:space:]]*listen:\).*|\1 $listen|" "$HERE/packaging/etc/easydns.yaml" >"$CONF.new"
	chown root:easydns "$CONF.new" && chmod 0640 "$CONF.new" && mv "$CONF.new" "$CONF"
elif [ -n "$LISTEN" ]; then
	sed -i "s|^\([[:space:]]*listen:\).*|\1 $listen|" "$CONF"
fi
if [ ! -f /etc/easydns/credentials/easydns-kek.cred ]; then
	# The key that encrypts secrets in the database, sealed with
	# systemd-creds (to the TPM when there is one).
	kek=$(/usr/bin/easydnsctl kek generate)
	printf %s "$kek" | systemd-creds encrypt --name=easydns-kek - /etc/easydns/credentials/easydns-kek.cred >>"$LOG" 2>&1 ||
		die "sealing the encryption key with systemd-creds failed (see $LOG)"
	unset kek
fi
chmod 0600 /etc/easydns/credentials/easydns-kek.cred
# Without a binlog entry: the database and its local account are created on
# each node by its own install. On the standby of an HA pair a logged write
# (root is not held back by read_only) is an errant GTID under this node's
# server_id, and the next replicated event stops replication (strict GTID
# mode): every upgrade of the standby would end in an archive and a re-seed.
run sh -c "mariadb --init-command='SET SESSION sql_log_bin=0' < '$HERE/packaging/sql/bootstrap.sql'"

# Monitoring (Prometheus, the exporters, Grafana and the dashboards) goes in
# before EasyDNS (re)starts: it adds the easydns account to the
# grafana group, which the API needs to reach Grafana's socket.
step "Installing Prometheus and Grafana (dashboards)"
run bash "$HERE/packaging/observability/install-observability.sh"
run systemctl daemon-reload
run systemctl enable easydns-net-guard.service easydns-firewall.service easydns-agent.service easydns-api.service easydns-ha.service
run systemctl restart easydns-agent.service
run systemctl restart easydns-api.service
# The HA controller (only on a node of a pair: the unit's condition) keeps
# running through an upgrade unless its binary or unit changed.
if [ -f "$HA_NODE" ]; then
	if ! systemctl is-active --quiet easydns-ha.service; then
		run systemctl start easydns-ha.service
	elif [ "$(ha_fingerprint)" != "$HA_BEFORE" ]; then
		run systemctl restart easydns-ha.service
	else
		note "HA controller unchanged: left running"
	fi
	# The standby keeps its files rendered from the replicated data (the
	# service skips itself on the active node).
	run systemctl enable --now easydns-ha-render.timer
fi

# ------------------------------------------------------------------- finish

# A node of an HA pair may be the standby, whose API runs in standby mode and
# answers 503 on everything but the standby page, /healthz and /api/v1/ha/*:
# there /api/v1/ha/role (served in both modes, no sign-in) says it is up.
ready_path=/api/v1/setup/status
[ -f "$HA_NODE" ] && ready_path=/api/v1/ha/role
step "Waiting for the web UI"
for _ in $(seq 1 60); do
	if curl -sk --max-time 2 -o /dev/null -w '%{http_code}' "https://$listen$ready_path" 2>/dev/null | grep -q '^200$'; then
		ready=1
		break
	fi
	sleep 1
done
[ "${ready:-0}" -eq 1 ] || die "the web UI did not come up: journalctl -u easydns-api -u easydns-agent"

# Lift the HA pair's maintenance mode (the controller may have restarted:
# wait for its socket).
if [ "$HA_MAINT" -eq 1 ]; then
	step "HA pair: leaving maintenance mode"
	for _ in $(seq 1 30); do
		[ -S "$HA_SOCK" ] && ha_maintenance false && {
			HA_MAINT=0; rm -f "$HA_MARK"
			break
		}
		sleep 1
	done
	[ "$HA_MAINT" -eq 0 ] || die "could not take the HA pair out of maintenance mode"
fi

echo
echo "${bold}EasyDNS is installed.${reset}"
echo "  Web UI:  $url"
token=/var/lib/easydns/setup-token
if [ -e "$HA_NODE" ]; then
	# A node of an HA pair: its users are the pair's (replicated from the
	# active node), and a standby's setup token is stale. Never print it.
	echo "  This node is part of an HA pair: sign in with the pair's users."
elif [ -s /var/lib/easydns/setup-token.sha256 ]; then
	echo "  Setup token: preseeded by the answer file (only its hash is on this node)."
elif [ -s "$token" ]; then
	echo "  Setup token (enter it in the web UI to create the first administrator):"
	echo "           $(cat "$token")"
	echo "  It is also in $token and is removed once the administrator exists."
fi
echo "  The browser warns about the certificate until you trust the appliance CA:"
echo "  download it from System > Certificate after signing in."
echo "  Install log: $LOG"
echo "  Next: sign in; the DNS setup wizard (/dns-setup) sets the listeners, the resolver and a first zone."
