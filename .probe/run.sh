#!/bin/sh
# Runs as root at the top of the source tree, on the runner, in the container or in the VM: build Diablo, run the chosen
# tests as user news. Always exits 0; the result is in .probe/out/summary.txt.
set -u
T=$(pwd); O=$T/.probe/out; mkdir -p "$O"
SAN=$(cat .probe/san); COUNT=$(cat .probe/count); OS=$(uname -s)
{
echo "== host $( (. /etc/os-release && echo "$PRETTY_NAME") 2>/dev/null || true) $(uname -srm)"
if [ "$SAN" != 0 ]; then E2E_SANITIZE=$SAN; export E2E_SANITIZE; fi
if ! E2E_FAKE_SENDMAIL=1 tests/e2e/ci/build-on-host > "$O/build.log" 2>&1; then
  echo "== BUILD FAILED"; tail -40 "$O/build.log"; echo "rc=4"; exit 0
fi
if [ -d .probe/oldsrc ]; then	# a second, older version: its programs for the tests that ask for E2E_OLD_BIN
  if ! (cd .probe/oldsrc && E2E_FAKE_SENDMAIL=1 tests/e2e/ci/build-on-host) > "$O/build-old.log" 2>&1; then
    echo "== BUILD FAILED (old version)"; tail -40 "$O/build-old.log"; echo "rc=4"; exit 0
  fi
  echo "== old version built: $(ls .probe/oldsrc/dbin | wc -l | tr -d ' ') files in dbin"
fi
grep -h 'warning:' "$O/build.log" build.log 2>/dev/null | sort -u | head -20
[ "$SAN" = 0 ] || echo "== sanitizer marker: $(cat e2e-sanitize 2>/dev/null || echo MISSING)"
chmod 755 tests/e2e/e2e.test; chmod -R a+rX .; chown news "$O"
cat > .probe/go.sh <<EOS
cd '$T/tests/e2e' || exit 3
[ "$OS" != NetBSD ] || { TMPDIR=/var/tmp; export TMPDIR; }
DIABLO_BIN='$T/dbin'; NNTP_TEST_DEADLINE=30s; E2E_OLD_BIN='$T/.probe/oldsrc/dbin'; export DIABLO_BIN NNTP_TEST_DEADLINE
[ ! -d "\$E2E_OLD_BIN" ] || export E2E_OLD_BIN
re=\$(cat '$T/.probe/re')
case \$re in
ALL:*) # the whole suite, ALL:<number of processes at once>
    sh ci/run-shards ./e2e.test "\${re#ALL:}" -test.count=$COUNT -test.timeout=2300s -test.v;;
*)  ./e2e.test -test.count=$COUNT -test.timeout=1600s -test.v -test.run "\$re";;
esac > '$O/run.log' 2>&1
EOS
chmod 755 .probe .probe/go.sh
case $(cat .probe/re) in SH:*) # a script of the commit, as root at the top of the built tree
  OUT=$O; export OUT; S=$(sed 's/^SH://' .probe/re)
  sh "$S" > "$O/run.log" 2>&1; rc=$?
  echo "== exit $rc script $S"; tail -n 60 "$O/run.log" | cut -c1-300; echo "rc=$rc"; exit 0;;
esac
case $OS in
Linux) su -s /bin/sh news -c "sh '$T/.probe/go.sh'";;
SunOS) su news -c "sh '$T/.probe/go.sh'";;
*) su -m news -c "sh '$T/.probe/go.sh'";;
esac
rc=$?
echo "== exit $rc PASS $(grep -c -- '--- PASS' "$O/run.log") FAIL $(grep -c -- '--- FAIL' "$O/run.log") SKIP $(grep -c -- '--- SKIP' "$O/run.log")"
grep -- '--- FAIL' "$O/run.log" | head -60
grep -E '_test\.go:[0-9]+:' "$O/run.log" | cut -c1-300 | tail -n 60
grep -E 'panic:|test timed out|no tests to run' "$O/run.log" | head -5
echo "rc=$rc"
} > "$O/summary.txt" 2>&1
exit 0
