# Probe only: run the speed tests of the regexp $SPD_RE as user news. Root, top of the built tree.
set -u
T=$(pwd)
apt-get -qq install -y strace >/dev/null 2>&1 || { apt-get -qq update; apt-get -qq install -y strace >/dev/null; }
sysctl -q -w kernel.yama.ptrace_scope=0
systemctl stop unattended-upgrades apt-daily.timer apt-daily-upgrade.timer man-db.timer 2>/dev/null
nproc; free -m | head -2; df -h /var/tmp /dev/shm; grep -m1 'model name' /proc/cpuinfo
mkdir -p /var/tmp/s; chown news /var/tmp/s
if [ "${SPD_TMPFS:-}" ]; then mount -t tmpfs -o size="$SPD_TMPFS" tmpfs /var/tmp/s; chown news /var/tmp/s; fi
cat > .probe/spd-go.sh <<EOS
cd '$T/tests/e2e' || exit 3
DIABLO_BIN='$T/dbin' E2E_OLD_BIN='$T/.probe/oldsrc/dbin' NNTP_TEST_DEADLINE=300s TMPDIR=/var/tmp/s
SPD_ROUNDS='${SPD_ROUNDS:-7}' SPD_DIV='${SPD_DIV:-1}' SPD_STRACE='${SPD_STRACE:-1}' SPD_ONLY='${SPD_ONLY:-}'
export DIABLO_BIN E2E_OLD_BIN NNTP_TEST_DEADLINE TMPDIR SPD_ROUNDS SPD_DIV SPD_STRACE SPD_ONLY
./e2e.test -test.timeout=${SPD_MAX:-1900}s -test.v -test.run '$SPD_RE'
EOS
chmod 755 .probe/spd-go.sh
su -s /bin/sh news -c "sh '$T/.probe/spd-go.sh'"; rc=$?
df -h /var/tmp | tail -1
exit $rc
