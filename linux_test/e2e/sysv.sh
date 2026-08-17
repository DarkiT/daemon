#!/bin/bash
set -euo pipefail
/opt/e2e/e2e install
test -f /etc/init.d/GoServiceExampleRun
cp /etc/init.d/GoServiceExampleRun /out/sysv.init
grep -q "network.target" /etc/init.d/GoServiceExampleRun
/opt/e2e/e2e uninstall
test ! -f /etc/init.d/GoServiceExampleRun
if /opt/e2e/e2e status; then
	echo "FAIL: status 不应作为 Control 成功" >&2
	exit 1
fi
echo "sysv OK"
