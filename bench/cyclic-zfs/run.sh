#!/usr/bin/env bash
# Manual, destructive benchmark confined to fresh children of a scratch parent.
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C

die() { echo "$*" >&2; exit 1; }
usage() {
    die "Usage: $0 --create-scratch pool/parent {smoke|sync|buffered|focus|probe|probe-full|expiry} [latency|throughput] [16K|128K]"
}
[[ $# -ge 3 && $# -le 5 && $1 == --create-scratch ]] || usage
parent=$2
mode=$3
bias=${4:-latency}
block=${5:-128K}
[[ "$parent" =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]*(/[a-zA-Z0-9][a-zA-Z0-9_.-]*)+$ ]] || usage
case "$mode" in
    smoke|sync|buffered|focus|probe|probe-full) ;;
    expiry) [[ $# == 3 && -x ${DEXPIRE:-} && -f $DEXPIRE ]] || die 'Set DEXPIRE to a trusted dexpire executable' ;;
    *) usage ;;
esac
[[ $bias == latency || $bias == throughput ]] || usage
[[ $block == 16K || $block == 128K ]] || usage
(( EUID == 0 )) || die 'The launcher requires root on an isolated Linux test host'
src=$(cd -- "$(dirname -- "$0")" && pwd -P)
pool=${parent%%/*}
prop() { zfs get -Hp -o value "$1" "$2"; }
mount=$(prop mountpoint "$parent")
[[ $mount =~ ^/[a-zA-Z0-9_./-]+$ && $mount != / && $(realpath -e "$mount") == "$mount" ]] || die 'Require a dedicated, mounted scratch dataset'
[[ $(findmnt -rn -o SOURCE -M "$mount") == "$parent" ]] || die 'Unexpected mount source'
[[ $(prop quota "$parent") =~ ^[1-9][0-9]*$ && $(prop available "$parent") -ge 8589934592 ]] || die 'Require a parent quota and 8 GiB available'
[[ $(zpool list -Ho health "$pool") == ONLINE ]] || die 'Pool is not online'
[[ $(stat -c %u "$mount") == 0 && -z $(find "$mount" -maxdepth 0 -perm /022 -print) ]] || die 'Use a root-owned parent without group/other write permission'
uid=$(id -u news)
gid=$(id -g news)
(( uid > 0 && gid > 0 )) || die 'Need a non-root news user'
# Serialize launchers on this parent, without leaving a lock file.
exec 9< "$mount"
flock -n 9 || die 'Scratch parent busy'
tag=cz-$(cat /proc/sys/kernel/random/uuid)
fs=$parent/$tag-f
vol=$parent/$tag-v
mp=$mount/$tag-f
unit=diablo-$tag.service
fs_guid= vol_guid= launched=
[[ ! -e $mp && ! -L $mp && ! -e /dev/zvol/$vol ]] || die 'Collision'

remove_child() {
    local child=$1 expected=$2
    if [[ -z $expected ]]; then
        if zfs list -H -o name "$child" >/dev/null 2>&1; then
            echo "Unverified child left intact: $child" >&2
            return 1
        fi
        return 0
    fi
    [[ $expected =~ ^[0-9]+$ && $(prop guid "$child") == "$expected" &&
        $(zfs list -rHt all -o name "$child") == "$child" ]] || return 1
    zfs destroy "$child" || return 1
    echo "REMOVED $child $expected"
}

finish() {
    local rc=$?
    trap - EXIT INT TERM HUP
    set +e
    cd /
    if [[ -n $launched ]] && systemctl is-active --quiet "$unit"; then
        systemctl stop "$unit" || exit 70
    fi
    remove_child "$vol" "$vol_guid" || rc=71
    if remove_child "$fs" "$fs_guid"; then
        if [[ -n $fs_guid && -d $mp && ! -L $mp ]]; then
            [[ $(findmnt -rn -o SOURCE -T "$mp") == "$parent" ]] && rmdir -- "$mp" || rc=72
        fi
    else
        rc=73
    fi
    if (( rc != 0 )); then
        echo "Check $fs and $vol for remaining scratch objects" >&2
    fi
    echo "EXIT $rc"
    exit "$rc"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' HUP TERM
echo "START $mode $bias $block $tag"
zfs create -o compression=off -o dedup=off -o recordsize=128K -o atime=off \
    -o primarycache=all -o logbias="$bias" -o sync=standard -o quota=4G -o mountpoint="$mp" "$fs"
fs_guid=$(prop guid "$fs")
[[ $(findmnt -rn -o SOURCE -M "$mp") == "$fs" ]] || die 'Wrong child mount'
chmod 711 "$mp"
install -d -o "$uid" -g "$gid" -m 700 "$mp/data"
install -m 644 "$src"/{workload,expiry,generation}.py "$mp/"
options=("--setenv=OVERDRIVE=${OVERDRIVE:-0}")
if [[ $mode == expiry ]]; then
    install -m 755 "$DEXPIRE" "$mp/dexpire"
    sha256sum "$mp/dexpire"
    if [[ -n ${DEXPIRE_LIBDIR:-} ]]; then
        [[ $DEXPIRE_LIBDIR =~ ^/[a-zA-Z0-9_./-]+$ && -d $DEXPIRE_LIBDIR ]] || die 'Bad library directory'
        options+=("--setenv=LD_LIBRARY_PATH=$DEXPIRE_LIBDIR")
    fi
else
    zfs create -V 2G -b "$block" -o volmode=dev -o compression=off -o dedup=off \
        -o primarycache=all -o logbias="$bias" -o sync=standard "$vol"
    vol_guid=$(prop guid "$vol")
    udevadm settle --timeout=10
    for _ in {1..20}; do [[ -b /dev/zvol/$vol ]] && break; sleep .2; done
    real=$(readlink -f "/dev/zvol/$vol")
    [[ $real =~ ^/dev/zd[0-9]+$ && -b $real && $(blockdev --getsize64 "$real") == 2147483648 ]] || die 'Wrong device or size'
    [[ $(/lib/udev/zvol_id "$real") == "$vol" && $(prop guid "$vol") == "$vol_guid" ]] || die 'Wrong ZVOL identity'
    [[ -z $(lsblk -no MOUNTPOINTS "$real" | tr -d '[:space:]') ]] || die 'Mounted device'
    zfs list -Hp -o name,compression,recordsize,volblocksize,primarycache,sync,logbias "$fs" "$vol"
    # This file is root-owned. The workload takes no caller-supplied device path.
    printf '%s\n' "$real" > "$mp/volume"
    chmod 644 "$mp/volume"
    chmod 600 "$real"
    chown "$uid:$gid" "$real"
    options+=(-p "DeviceAllow=$real rw")
fi
launched=yes
systemd-run --quiet --wait --collect --pipe --unit="$unit" --working-directory="$mp/data" \
    -p User=news -p "Group=$gid" -p MemoryMax=2G -p MemorySwapMax=0 -p CPUQuota=200% \
    -p TasksMax=16 -p NoNewPrivileges=yes -p PrivateNetwork=yes -p ProtectSystem=strict \
    -p "ReadWritePaths=$mp/data" -p DevicePolicy=closed -p RuntimeMaxSec=480 -p TimeoutStopSec=10 \
    "${options[@]}" /usr/bin/python3 -I -B -u "$mp/workload.py" "$mode" "$pool"
