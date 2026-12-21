#!/bin/sh
# Runtime-only kernel tuning for the load tests on Ubuntu 24.04. Nothing is
# written to /etc; a reboot or `revert` restores the previous values.
# Usage: sudo sh server-tune.sh apply|revert|status
set -eu

saved=/var/tmp/pulse-tune.saved
keys="fs.file-max fs.nr_open net.core.somaxconn net.ipv4.tcp_max_syn_backlog
net.ipv4.ip_local_port_range net.ipv4.tcp_tw_reuse net.core.netdev_max_backlog
net.core.rmem_max net.core.wmem_max net.ipv4.tcp_rmem net.ipv4.tcp_wmem
net.ipv4.tcp_mem net.ipv4.tcp_fin_timeout net.ipv4.tcp_max_orphans
net.netfilter.nf_conntrack_max net.netfilter.nf_conntrack_buckets
net.netfilter.nf_conntrack_tcp_timeout_established"

status() {
	for k in $keys; do
		printf '%s = %s\n' "$k" "$(sysctl -n "$k" 2>/dev/null || echo n/a)"
	done
	printf 'ulimit -n (this shell) = %s\n' "$(ulimit -n)"
	printf 'cpu governor = %s\n' "$(cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor 2>/dev/null || echo n/a)"
	printf 'conntrack loaded = %s\n' "$(lsmod | grep -q '^nf_conntrack' && echo yes || echo no)"
}

apply() {
	if [ ! -f "$saved" ]; then
		for k in $keys; do
			v=$(sysctl -n "$k" 2>/dev/null) && printf '%s=%s\n' "$k" "$v"
		done >"$saved"
	fi
	sysctl -q -w fs.file-max=4194304 fs.nr_open=4194304
	sysctl -q -w net.core.somaxconn=65535 net.ipv4.tcp_max_syn_backlog=65535
	sysctl -q -w net.ipv4.ip_local_port_range="1024 65535" net.ipv4.tcp_tw_reuse=1
	sysctl -q -w net.core.netdev_max_backlog=65535
	sysctl -q -w net.core.rmem_max=16777216 net.core.wmem_max=16777216
	sysctl -q -w net.ipv4.tcp_rmem="4096 16384 16777216" net.ipv4.tcp_wmem="4096 16384 16777216"
	# The default tcp_mem ceiling is ~9% of RAM; hundreds of thousands of sockets
	# under a broadcast burst hit pressure mode. Use a quarter of RAM, in pages.
	pages=$(awk '/MemTotal/ {print int($2 / 4 / 4)}' /proc/meminfo)
	sysctl -q -w net.ipv4.tcp_mem="$((pages / 2)) $((pages * 2 / 3)) $pages"
	sysctl -q -w net.ipv4.tcp_fin_timeout=15 net.ipv4.tcp_max_orphans=262144
	# ufw pulls in conntrack, whose memory-scaled default table drops new flows once full.
	sysctl -q -w net.netfilter.nf_conntrack_max=4194304 2>/dev/null || true
	sysctl -q -w net.netfilter.nf_conntrack_buckets=1048576 2>/dev/null || true
	sysctl -q -w net.netfilter.nf_conntrack_tcp_timeout_established=1200 2>/dev/null || true
	for g in /sys/devices/system/cpu/cpu*/cpufreq/scaling_governor; do
		if [ -w "$g" ]; then echo performance >"$g"; fi
	done
	status
	echo "raise the fd limit in the shell that runs the tests: ulimit -n 2097152 (as root) or"
	echo "  sudo prlimit --pid <shell pid> --nofile=2097152:2097152"
}

revert() {
	[ -f "$saved" ] || { echo "nothing saved"; exit 0; }
	while IFS='=' read -r k v; do
		sysctl -q -w "$k=$v" 2>/dev/null || true
	done <"$saved"
	rm -f "$saved"
	status
}

case "${1:-status}" in
apply) apply ;;
revert) revert ;;
status) status ;;
*) echo "usage: $0 apply|revert|status" >&2; exit 2 ;;
esac
