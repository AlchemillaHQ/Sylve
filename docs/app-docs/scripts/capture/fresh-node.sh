#!/bin/sh
# Run a fresh, uninitialized Sylve in a VNET jail, for capturing screens that
# only exist before initialization (the initialization dialog and its review).
#
#   doas sh scripts/capture/fresh-node.sh up      # create or update, then start
#   doas sh scripts/capture/fresh-node.sh reset   # forget initialization state
#   doas sh scripts/capture/fresh-node.sh status
#   doas sh scripts/capture/fresh-node.sh down    # stop and destroy everything
#
# Requirements: a FreeBSD host using pkgbase (the FreeBSD-base repository
# enabled), so the jail gets the same base system the Sylve binary was built
# against, and a Sylve binary built on this host with the web UI embedded
# (`make build`, which writes bin/sylve).
#
# Settings (environment):
#   CAPTURE_DATASET  ZFS dataset for the jail root (default: <first pool>/docs-capture)
#   CAPTURE_JAIL     jail name (default: docs-capture)
#   CAPTURE_NET      first three octets of a free /30 (default: 10.99.0; host .1, jail .2)
#   SYLVE_BIN        Sylve binary to run (default: bin/sylve in the repository)
#
# The jail is created with jail(8) parameters only, so nothing is added to the
# host's jail configuration and it does not return after a reboot. The jailed
# Sylve is never initialized by this script; `down` removes the jail, its
# epair, and the dataset.

set -eu

JAIL=${CAPTURE_JAIL:-docs-capture}
NET=${CAPTURE_NET:-10.99.0}
HOST_IP="$NET.1"
JAIL_IP="$NET.2"
EPAIR=dcap
MARKER=org.sylve:docs-capture
REPO_ROOT=$(cd "$(dirname "$0")/../../../.." && pwd)
SYLVE_BIN=${SYLVE_BIN:-$REPO_ROOT/bin/sylve}

die() {
	echo "fresh-node: $*" >&2
	exit 1
}

[ "$(id -u)" -eq 0 ] || die "run as root (for example with doas)"
[ "$(uname -s)" = FreeBSD ] || die "needs a FreeBSD host"

if [ -n "${CAPTURE_DATASET:-}" ]; then
	DATASET=$CAPTURE_DATASET
else
	DATASET="$(zpool list -H -o name | head -1)/docs-capture"
fi

dataset_exists() { zfs list -H -o name "$DATASET" >/dev/null 2>&1; }
ours() { [ "$(zfs get -H -o value "$MARKER" "$DATASET" 2>/dev/null)" = yes ]; }
root_dir() { zfs get -H -o value mountpoint "$DATASET"; }
running() { jls -j "$JAIL" jid >/dev/null 2>&1; }

install_base() {
	root=$1
	abi=$(pkg config ABI)
	mkdir -p "$root/usr/share/keys"
	cp -a /usr/share/keys/pkg* "$root/usr/share/keys/" 2>/dev/null || true
	echo "Installing the FreeBSD base system ($abi) into $root"
	IGNORE_OSVERSION=yes pkg -r "$root" -o ABI="$abi" install -y -r FreeBSD-base \
		FreeBSD-set-minimal-jail FreeBSD-utilities FreeBSD-rdma-lib FreeBSD-zfs FreeBSD-pf FreeBSD-pam-lib ||
		die "installing the base system failed; is the FreeBSD-base repository enabled?"
	# Sylve's package checks need pkg itself. The ports repository is called
	# FreeBSD-ports on FreeBSD 16 and FreeBSD before that.
	for repo in FreeBSD-ports FreeBSD; do
		if IGNORE_OSVERSION=yes pkg -r "$root" install -y -r "$repo" pkg >/dev/null 2>&1; then
			return 0
		fi
	done
	die "installing pkg into the jail failed"
}

write_config() {
	root=$1
	password=$(openssl rand -base64 24 | tr -dc 'A-Za-z0-9' | cut -c1-20)
	mkdir -p "$root/usr/local/etc/sylve" "$root/var/db/sylve"
	umask 077
	cat >"$root/usr/local/etc/sylve/config.json" <<EOF
{
  "environment": "production",
  "proxyToVite": false,
  "profile": false,
  "ip": "",
  "port": 443,
  "httpPort": 80,
  "logLevel": 3,
  "dataPath": "/var/db/sylve",
  "auth": { "enablePAM": false, "pamService": "login" },
  "admin": { "email": "admin@sylve.local", "password": "$password", "forcePasswordReset": false },
  "raft": { "reset": false },
  "btt": { "dht": { "enabled": false, "port": 7246 } },
  "jails": { "disableDevFS": false },
  "zfs": { "tune": false },
  "metrics": { "enabled": false },
  "trustedProxies": []
}
EOF
	printf '%s\n' "$password" >"$root/root/capture-password"
}

start_sylve() {
	# -f detaches daemon(8) from this script's output, so piping `up` into
	# another command does not wait on the jailed Sylve forever.
	jexec "$JAIL" daemon -f -o /var/log/sylve.log -p /var/run/sylve.pid \
		/usr/local/sbin/sylve -c /usr/local/etc/sylve/config.json </dev/null >/dev/null 2>&1
	printf 'Waiting for Sylve at https://%s ' "$JAIL_IP"
	i=0
	# Sylve's self-signed certificate names neither the peer nor this address.
	until fetch -q -o /dev/null --no-verify-peer --no-verify-hostname "https://$JAIL_IP/" 2>/dev/null; do
		i=$((i + 1))
		[ "$i" -lt 60 ] || die "Sylve did not answer; see $(root_dir)/var/log/sylve.log"
		printf '.'
		sleep 2
	done
	echo ' ready.'
}

stop_sylve() {
	jexec "$JAIL" sh -c '[ -f /var/run/sylve.pid ] && pkill -F /var/run/sylve.pid' 2>/dev/null || true
	i=0
	while jexec "$JAIL" pgrep -q -x sylve 2>/dev/null && [ "$i" -lt 15 ]; do
		i=$((i + 1))
		sleep 1
	done
}

print_env() {
	echo
	echo "Fresh Sylve: https://$JAIL_IP (user admin). Capture with:"
	echo "  SYLVE_URL=https://$JAIL_IP SYLVE_PASSWORD=$(cat "$(root_dir)/root/capture-password") npm run capture -- <page>"
}

cmd_up() {
	if dataset_exists; then
		ours || die "$DATASET exists and was not created by this script"
	else
		ifconfig | grep -q "inet $NET\." && die "$NET.0/30 is already in use; set CAPTURE_NET"
		zfs create -o "$MARKER=yes" "$DATASET"
		install_base "$(root_dir)"
	fi
	root=$(root_dir)

	[ -x "$SYLVE_BIN" ] || die "no Sylve binary at $SYLVE_BIN; run 'make build' or set SYLVE_BIN"
	running && stop_sylve
	mkdir -p "$root/usr/local/sbin"
	cp "$SYLVE_BIN" "$root/usr/local/sbin/sylve"
	missing=$(chroot "$root" /usr/bin/ldd /usr/local/sbin/sylve 2>&1 | grep 'not found' || true)
	[ -z "$missing" ] || die "the binary needs libraries the jail does not have: $missing"
	[ -f "$root/usr/local/etc/sylve/config.json" ] || write_config "$root"

	if ! running; then
		ifconfig "${EPAIR}a" >/dev/null 2>&1 && die "interface ${EPAIR}a already exists"
		a=$(ifconfig epair create)
		ifconfig "$a" name "${EPAIR}a" >/dev/null
		ifconfig "${a%a}b" name "${EPAIR}b" >/dev/null
		ifconfig "${EPAIR}a" inet "$HOST_IP/30" up
		# A devfs left behind by a jail removed by hand would be mounted twice.
		umount "$root/dev" 2>/dev/null || true
		jail -c name="$JAIL" path="$root" host.hostname=sylve-docs \
			vnet vnet.interface="${EPAIR}b" persist mount.devfs devfs_ruleset=5 allow.raw_sockets
		jexec "$JAIL" ifconfig lo0 inet 127.0.0.1/8 up
		jexec "$JAIL" ifconfig "${EPAIR}b" inet "$JAIL_IP/30" up
	fi
	start_sylve
	print_env
}

cmd_reset() {
	running || die "the jail is not running; use 'up' first"
	stop_sylve
	rm -rf "$(root_dir)/var/db/sylve"
	mkdir -p "$(root_dir)/var/db/sylve"
	start_sylve
	echo "Sylve in $JAIL is uninitialized again."
}

cmd_status() {
	if ! dataset_exists; then
		echo "No capture jail ($DATASET does not exist)."
		return 0
	fi
	if running; then
		echo "Jail $JAIL is running on $DATASET."
		print_env
	else
		echo "$DATASET exists, but jail $JAIL is not running. Start it with 'up'."
	fi
}

cmd_down() {
	if dataset_exists; then
		ours || die "$DATASET was not created by this script; not destroying it"
	fi
	if running; then
		stop_sylve
		jail -r "$JAIL"
	fi
	ifconfig "${EPAIR}a" destroy 2>/dev/null || true
	if dataset_exists; then
		# jail -r does not unmount the devfs that `jail -c mount.devfs` mounted.
		umount "$(root_dir)/dev" 2>/dev/null || true
		# A just-removed jail can hold its root busy for a moment.
		i=0
		until zfs destroy -r "$DATASET" 2>/dev/null; do
			i=$((i + 1))
			[ "$i" -lt 10 ] || die "could not destroy $DATASET; check for processes using $(root_dir)"
			sleep 1
		done
	fi
	echo "Capture jail removed."
}

case "${1:-}" in
up) cmd_up ;;
reset) cmd_reset ;;
status) cmd_status ;;
down) cmd_down ;;
*)
	echo "usage: $0 up | reset | status | down" >&2
	exit 1
	;;
esac
