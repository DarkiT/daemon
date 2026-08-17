#!/bin/bash
# ubuntu：Detect 走 systemd，按生成 unit 真正 start/status/stop，并校验 Type=notify / READY=1。
set -euo pipefail
echo "pid1=$(cat /proc/1/comm)"
test "$(cat /proc/1/comm)" = "systemd"

/opt/e2e/e2e install
test -f /etc/systemd/system/GoServiceExampleRun.service
cp /etc/systemd/system/GoServiceExampleRun.service /out/systemd.unit
grep -q "^Type=notify$" /etc/systemd/system/GoServiceExampleRun.service
grep -q "^After=network.target$" /etc/systemd/system/GoServiceExampleRun.service
grep -q "^Restart=on-failure$" /etc/systemd/system/GoServiceExampleRun.service
if grep -q "Type=notifyExecStart\|After=network.targetBefore\|Restart=on-failureRestartSec" \
	/etc/systemd/system/GoServiceExampleRun.service; then
	echo "FAIL: systemd unit 指令粘连" >&2
	cat /etc/systemd/system/GoServiceExampleRun.service >&2
	exit 1
fi

if /opt/e2e/e2e install; then
	echo "FAIL: 二次 install 应失败" >&2
	exit 1
fi

echo "# MARKER" >> /etc/systemd/system/GoServiceExampleRun.service
/opt/e2e/e2e reinstall
if grep -q MARKER /etc/systemd/system/GoServiceExampleRun.service; then
	echo "FAIL: reinstall 未覆盖 unit" >&2
	exit 1
fi
cp /etc/systemd/system/GoServiceExampleRun.service /out/systemd.unit

test "$(/opt/e2e/e2e status)" = "stopped"
/opt/e2e/e2e start
test "$(/opt/e2e/e2e status)" = "running"
if ! ls -l /proc/[0-9]*/exe 2>/dev/null | grep -q /opt/e2e/e2e; then
	echo "FAIL: start 后进程不存在" >&2
	exit 1
fi
test -f /tmp/e2e-notify.ok
grep -q "READY=1" /tmp/e2e-notify.ok
cp /tmp/e2e-notify.ok /out/systemd.notify
sleep 2.2
if ! ls -l /proc/[0-9]*/exe 2>/dev/null | grep -q /opt/e2e/e2e; then
	echo "FAIL: start 后进程退出" >&2
	exit 1
fi

/opt/e2e/e2e stop
test "$(/opt/e2e/e2e status)" = "stopped"
if ls -l /proc/[0-9]*/exe 2>/dev/null | grep -q /opt/e2e/e2e; then
	echo "FAIL: stop 后进程仍在" >&2
	exit 1
fi

/opt/e2e/e2e start
/opt/e2e/e2e restart
test "$(/opt/e2e/e2e status)" = "running"
/opt/e2e/e2e stop

/opt/e2e/e2e uninstall
test ! -f /etc/systemd/system/GoServiceExampleRun.service
cp /tmp/systemctl.log /out/systemctl.log
echo "systemd live OK"
