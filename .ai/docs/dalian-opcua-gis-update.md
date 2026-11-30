# 大连市内工程 · OPC UA 扫描与 GIS 二维更新

更新现有的麒麟 Linux x86_64 工程。OPC UA 扫描增加变量浏览、NodeId 和批量添加。GIS 在浏览器无法运行 WebGL 时自动进入离线二维地图，继续显示地区边界、站标和实时浮窗。已配置目标工艺画面的站点可正常打开画面。

## 现场更新

将 `dalian-hmi-update-linux-amd64.tar.gz` 拷到麒麟机的 `/kl-query-test`。在现有平台的启动终端按 `Ctrl+C`，等平台和配套 PostgreSQL 退出，再在 root 终端执行：

```bash
cd /opt/dalian-hmi &&
./dalian-unpack-linux-amd64 /kl-query-test/dalian-hmi-update-linux-amd64.tar.gz ./dalian-update-scan-map &&
bash ./dalian-update-scan-map/update.sh &&
runuser -u dalianhmi -- bash /opt/dalian-hmi/dalian-app/start.sh
```

脚本会备份旧程序与 Web 文件。现有的 `data-pg` 继续作为工程数据目录。完成后在 Chrome 按 `Ctrl+Shift+R` 刷新。更新只需要停止并重新启动本项目的进程，无需重启麒麟系统。

## 扫描变量

以管理员打开 `http://127.0.0.1:18080/?view=developer`。进入「配置 → 采集来源」，在 OPC UA 来源右侧点「扫描变量」。在打开的弹窗里选站点，再点「扫描 OPC UA 变量」。可按名称、浏览路径或 NodeId 搜索，选中需要的条目后添加。在「配置」菜单应用采集配置，再在来源页点「连接」开始实时采集。

扫描使用临时只读连接，每次浏览最多返回 4096 个点。变量值可读时按值识别类型，类型待确认的点可手动选择。运行态地图入口为 `http://127.0.0.1:18080/?view=gis`。若需要查看二维地图，可以直接打开 `http://127.0.0.1:18080/gis/map.html?map=2d`。
