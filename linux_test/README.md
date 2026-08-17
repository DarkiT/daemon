## Docker images to help vet linux configurations.

Although the actual init systems won't run in docker,
it may still be usefull to attempt to run it in different
environments.

真实安装与启停见 `e2e/run.sh`：ubuntu/debian SysV、alpine OpenRC、ubuntu systemd 检测路径下对 `example/run` 执行 install、检查生成配置、start/status/stop、uninstall。

