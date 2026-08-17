#!/bin/sh
set -eu
apk add --no-cache openrc >/tmp/apk.log
/opt/e2e/e2e install
test -f /etc/init.d/GoServiceExampleRun
cp /etc/init.d/GoServiceExampleRun /out/openrc.init
grep -q "network.target" /etc/init.d/GoServiceExampleRun
/opt/e2e/e2e uninstall
test ! -f /etc/init.d/GoServiceExampleRun
echo "openrc OK"
