#!/usr/bin/env bash
# Installs BIND (bind9, with named-checkconf, named-checkzone,
# named-compilezone, rndc and dig) from the Ubuntu archive, stopped and
# disabled: the first DNS deployment from the web UI writes its configuration
# (only once named-checkconf -z accepts it), then enables and starts named.
# Safe on upgrades: an installed BIND is left as it is.
# Usage (root): install-bind.sh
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
export DEBIAN_FRONTEND=noninteractive
APT=(apt-get -y -q -o DPkg::Lock::Timeout=900 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold --no-install-recommends)
pkgs=(bind9 bind9-utils bind9-dnsutils)

installed() { dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q '^install ok installed$'; }

# Ubuntu confines dig with AppArmor. Signed lookups (POST /dns/lookup with a
# TSIG key) hand dig one key in a root-only file under /run/easydns/lookup
# for the run; the local rule lets the profile read those files and nothing
# else of /run. Appended to the administrator's local file once; the
# profile is reloaded when the rule was added.
dig_apparmor() {
	local prof=/etc/apparmor.d/dig local=/etc/apparmor.d/local/dig
	local rule='/run/easydns/lookup/*.key r,'
	[ -f "$prof" ] || return 0
	grep -qxF "$rule" "$local" 2>/dev/null && return 0
	mkdir -p /etc/apparmor.d/local
	printf '# EasyDNS: signed lookups read one TSIG key file here (removed after the run).\n%s\n' "$rule" >>"$local"
	if command -v apparmor_parser >/dev/null && [ -d /sys/kernel/security/apparmor ]; then
		apparmor_parser -r "$prof" || echo "install-bind.sh: warning: could not reload the dig AppArmor profile" >&2
	fi
	echo "dig may read /run/easydns/lookup/*.key (signed lookups)"
}

newly=()
for p in "${pkgs[@]}"; do installed "$p" || newly+=("$p"); done
if [ ${#newly[@]} -eq 0 ]; then
	dig_apparmor
	echo "BIND is installed"
	exit 0
fi

# BIND must not start with the stock configuration (it would answer on
# every address and recurse for anyone until the deployment configures it).
policy=/usr/sbin/policy-rc.d
if [ ! -e "$policy" ]; then
	printf '#!/bin/sh\nexit 101\n' >"$policy" && chmod 0755 "$policy"
	trap 'rm -f "$policy"' EXIT
fi
apt_update
"${APT[@]}" install "${newly[@]}"
if [[ " ${newly[*]} " == *" bind9 "* ]]; then
	systemctl disable --now named.service 2>/dev/null || true
fi
dig_apparmor
echo "BIND installed (stopped and disabled until the first DNS deployment)"
