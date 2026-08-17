#!/bin/sh
# alpine：真实 OpenRC 安装、生成脚本、start/status/stop、再卸载。
set -eu

apk add --no-cache openrc >/tmp/apk.log
mkdir -p /run/openrc/started /run/openrc/starting /run/openrc/inactive /run/openrc/stopping /var/log
echo default >/run/openrc/softlevel
echo default >/softlevel
echo "rc_cgroup_mode=off" >>/etc/rc.conf
rc-status -a >/tmp/rc-status.txt || true

/opt/e2e/e2e install
test -f /etc/init.d/GoServiceExampleRun
cp /etc/init.d/GoServiceExampleRun /out/openrc.init
grep -q "network.target" /etc/init.d/GoServiceExampleRun
if grep -q "need netuse\|use .*before\|depend() {need" /etc/init.d/GoServiceExampleRun; then
	echo "FAIL: OpenRC 依赖粘连" >&2
	exit 1
fi
grep -q "^    use network.target$" /etc/init.d/GoServiceExampleRun

if /opt/e2e/e2e install; then
	echo "FAIL: 二次 install 应失败" >&2
	exit 1
fi

echo "# MARKER" >>/etc/init.d/GoServiceExampleRun
/opt/e2e/e2e reinstall
if grep -q MARKER /etc/init.d/GoServiceExampleRun; then
	echo "FAIL: reinstall 未覆盖 OpenRC 脚本" >&2
	exit 1
fi
cp /etc/init.d/GoServiceExampleRun /out/openrc.init

test "$(/opt/e2e/e2e status)" = "stopped"
/opt/e2e/e2e start
test "$(/opt/e2e/e2e status)" = "running"
if ! ls -l /proc/[0-9]*/exe 2>/dev/null | grep -q /opt/e2e/e2e; then
	echo "FAIL: start 后进程不存在" >&2
	exit 1
fi
sleep 2.2
cat /var/log/GoServiceExampleRun.log /var/log/GoServiceExampleRun.err >/out/openrc.run.log 2>/dev/null || true
if ! grep -q "running on linux-openrc" /out/openrc.run.log; then
	echo "FAIL: OpenRC 服务未写出运行日志" >&2
	cat /out/openrc.run.log >&2 || true
	exit 1
fi

/opt/e2e/e2e stop
test "$(/opt/e2e/e2e status)" = "stopped"
if ls -l /proc/[0-9]*/exe 2>/dev/null | grep -q /opt/e2e/e2e; then
	echo "FAIL: stop 后进程仍在" >&2
	exit 1
fi

/opt/e2e/e2e uninstall
test ! -f /etc/init.d/GoServiceExampleRun
echo "openrc live OK"
