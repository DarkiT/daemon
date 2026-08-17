## Docker images to help vet linux configurations.

Although the actual init systems won't run in docker,
it may still be usefull to attempt to run it in different
environments.

真实安装路径实测见 `e2e/run.sh`：在 ubuntu SysV、alpine OpenRC 与 systemd 检测路径下对 `example/run` 执行 install / 检查单元文件 / uninstall。

