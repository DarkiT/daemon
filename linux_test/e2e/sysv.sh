#!/bin/bash
# ubuntu/debian：真实 SysV 安装、生成脚本、start/status/stop、再卸载。
set -euo pipefail

/opt/e2e/e2e install
test -f /etc/init.d/GoServiceExampleRun
cp /etc/init.d/GoServiceExampleRun /out/sysv.init
grep -q "network.target" /etc/init.d/GoServiceExampleRun
if grep -q "network.target# " /etc/init.d/GoServiceExampleRun; then
	echo "FAIL: SysV 依赖粘连" >&2
	exit 1
fi

if /opt/e2e/e2e install; then
	echo "FAIL: 二次 install 应失败" >&2
	exit 1
fi

echo "# MARKER" >> /etc/init.d/GoServiceExampleRun
/opt/e2e/e2e reinstall
if grep -q MARKER /etc/init.d/GoServiceExampleRun; then
	echo "FAIL: reinstall 未覆盖 init 脚本" >&2
	exit 1
fi
cp /etc/init.d/GoServiceExampleRun /out/sysv.init

status="$(/opt/e2e/e2e status)"
echo "status_before_start=${status}"
test "${status}" = "stopped"

/opt/e2e/e2e start
status="$(/opt/e2e/e2e status)"
echo "status_after_start=${status}"
test "${status}" = "running"
if ! grep -q . /proc/"$(cat /var/run/GoServiceExampleRun.pid)"/comm 2>/dev/null; then
	echo "FAIL: start 后进程不存在" >&2
	exit 1
fi
sleep 2.2
cat /var/log/GoServiceExampleRun.log /var/log/GoServiceExampleRun.err > /out/sysv.run.log 2>/dev/null || true
if ! grep -q "running on linux-systemv" /out/sysv.run.log; then
	echo "FAIL: 服务未写出运行日志" >&2
	cat /out/sysv.run.log >&2 || true
	exit 1
fi

/opt/e2e/e2e stop
status="$(/opt/e2e/e2e status)"
echo "status_after_stop=${status}"
test "${status}" = "stopped"
if [ -f /var/run/GoServiceExampleRun.pid ] && [ -d /proc/"$(cat /var/run/GoServiceExampleRun.pid)" ]; then
	echo "FAIL: stop 后进程仍在" >&2
	exit 1
fi

/opt/e2e/e2e start
/opt/e2e/e2e restart
test "$(/opt/e2e/e2e status)" = "running"
/opt/e2e/e2e stop

/opt/e2e/e2e uninstall
test ! -f /etc/init.d/GoServiceExampleRun
echo "sysv live OK"
