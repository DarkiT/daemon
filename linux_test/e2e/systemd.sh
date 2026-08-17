#!/bin/bash
set -euo pipefail
echo "pid1=$(cat /proc/1/comm)"
/opt/e2e/e2e install
test -f /etc/systemd/system/GoServiceExampleRun.service
cp /etc/systemd/system/GoServiceExampleRun.service /out/systemd.unit
/opt/e2e/e2e start
/opt/e2e/e2e stop
/opt/e2e/e2e uninstall
test ! -f /etc/systemd/system/GoServiceExampleRun.service
cp /tmp/systemctl.log /out/systemctl.log
echo "systemd path OK"
