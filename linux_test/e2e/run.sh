#!/usr/bin/env bash
# 在 SysV / OpenRC / systemd 发行版容器里对 example/run 做真实安装、生成配置与启停控制。
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
BIN_DIR="$HERE/.bin"
BIN="$BIN_DIR/e2e"
OUT="$BIN_DIR/out"
rm -rf "$BIN_DIR"
mkdir -p "$OUT"
trap 'rm -rf "$BIN_DIR"' EXIT

echo "==> 静态编译 example/run 与 systemd 控制桩"
CGO_ENABLED=0 go build -trimpath -o "$BIN" "$ROOT/example/run"
CGO_ENABLED=0 go build -trimpath -o "$BIN_DIR/systemctl" "$HERE/systemctl_stub.go"

assert_file_contains() {
	local file="$1"
	local needle="$2"
	if ! grep -q -- "$needle" "$file"; then
		echo "FAIL: $file 缺少: $needle" >&2
		echo "----- $file -----" >&2
		cat "$file" >&2
		return 1
	fi
}

assert_own_line() {
	local file="$1"
	local needle="$2"
	if ! grep -q -- "^${needle}$" "$file"; then
		echo "FAIL: $file 缺少独立行: $needle" >&2
		echo "----- $file -----" >&2
		cat "$file" >&2
		return 1
	fi
}

echo "==> 本机：示例编译与 logging -emit-config"
go test "$ROOT/example/run" "$ROOT/example/simple" "$ROOT/example/logging" "$ROOT/example/advanced" "$ROOT/example/stopPause" "$ROOT/example/runner"
emit_dir="$(mktemp -d)"
go run "$ROOT/example/logging" -emit-config "$emit_dir"
test -s "$emit_dir/logrotate.conf"
test -s "$emit_dir/journald.conf"
test -s "$emit_dir/windows-eventlog.ps1"
rm -rf "$emit_dir"

echo "==> 交叉编译 example/run (windows/darwin)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o "$BIN_DIR/e2e.exe" "$ROOT/example/run"
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o "$BIN_DIR/e2e-darwin" "$ROOT/example/run"

cat >"$BIN_DIR/fake_systemd.go" <<'EOF'
package main

import (
	"os"
	"os/signal"
	"syscall"
)

func main() {
	_ = os.MkdirAll("/run/systemd/system", 0o755)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, os.Interrupt)
	<-ch
}
EOF
CGO_ENABLED=0 go build -o "$BIN_DIR/systemd" "$BIN_DIR/fake_systemd.go"

echo "==> 拉取发行版镜像"
docker pull --quiet alpine:3.20
docker pull --quiet ubuntu:22.04
docker pull --quiet debian:12

run_sysv() {
	local image="$1"
	local tag="$2"
	echo "==> [sysv] $image 安装 / 生成脚本 / start-status-stop / 卸载"
	docker run --rm --network=host \
		-v "$BIN_DIR:/opt/e2e:ro" \
		-v "$OUT:/out" \
		-v "$HERE/sysv.sh:/tmp/sysv.sh:ro" \
		"$image" bash /tmp/sysv.sh
	assert_file_contains "$OUT/sysv.init" "network.target"
	assert_file_contains "$OUT/sysv.init" "Should-Start: network.target"
	assert_file_contains "$OUT/sysv.run.log" "running on linux-systemv"
	cp "$OUT/sysv.init" "$OUT/sysv.${tag}.init"
	echo "----- sysv ($image) init 片段 -----"
	head -n 25 "$OUT/sysv.init"
}

run_sysv ubuntu:22.04 ubuntu
run_sysv debian:12 debian

echo "==> [openrc] alpine:3.20 安装 / 生成脚本 / start-status-stop / 卸载"
docker run --rm --network=host \
	-v "$BIN_DIR:/opt/e2e:ro" \
	-v "$OUT:/out" \
	-v "$HERE/openrc.sh:/tmp/openrc.sh:ro" \
	alpine:3.20 sh /tmp/openrc.sh
assert_file_contains "$OUT/openrc.init" "network.target"
assert_own_line "$OUT/openrc.init" "    use network.target"
assert_file_contains "$OUT/openrc.run.log" "running on linux-openrc"
echo "----- openrc init 片段 -----"
head -n 40 "$OUT/openrc.init"

echo "==> [systemd] ubuntu:22.04 Detect+Install，并按 unit 真正启停"
cid="$(docker run -d --network=host --entrypoint /opt/e2e/systemd \
	-v "$BIN_DIR:/opt/e2e:ro" \
	-v "$OUT:/out" \
	-v "$HERE/systemd.sh:/tmp/systemd.sh:ro" \
	ubuntu:22.04)"
cleanup_sd() { docker rm -f "$cid" >/dev/null 2>&1 || true; }
trap 'cleanup_sd; rm -rf "$BIN_DIR"' EXIT

for i in $(seq 1 20); do
	if docker exec "$cid" test -d /run/systemd/system; then
		break
	fi
	sleep 0.2
	if [ "$i" -eq 20 ]; then
		echo "FAIL: systemd 桩未创建 /run/systemd/system" >&2
		docker logs "$cid" || true
		exit 1
	fi
done

docker exec -e PATH=/opt/e2e:/usr/sbin:/usr/bin:/sbin:/bin "$cid" bash /tmp/systemd.sh

assert_own_line "$OUT/systemd.unit" "After=network.target"
assert_own_line "$OUT/systemd.unit" "Restart=on-failure"
assert_own_line "$OUT/systemd.unit" "RestartSec=3"
assert_own_line "$OUT/systemd.unit" "Type=notify"
assert_own_line "$OUT/systemd.unit" "WantedBy=multi-user.target"
assert_file_contains "$OUT/systemd.unit" "/opt/e2e/e2e"
assert_file_contains "$OUT/systemd.notify" "READY=1"
assert_file_contains "$OUT/systemctl.log" "enable"
assert_file_contains "$OUT/systemctl.log" "daemon-reload"
assert_file_contains "$OUT/systemctl.log" "start"
assert_file_contains "$OUT/systemctl.log" "stop"
assert_file_contains "$OUT/systemctl.log" "is-active"
echo "----- systemd unit -----"
cat "$OUT/systemd.unit"
echo "----- systemd notify -----"
cat "$OUT/systemd.notify"
echo "----- systemctl 调用 -----"
cat "$OUT/systemctl.log"

cleanup_sd
trap 'rm -rf "$BIN_DIR"' EXIT

echo "==> 全部发行版真实启停实测通过"
