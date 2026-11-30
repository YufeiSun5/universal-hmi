# 大连市内工程 · 离线地图、OPC UA 与 KingHistorian

更新现有的麒麟 Linux x86_64 工程。GIS 直接打开大连本地卫星地图，显示中山、西岗、沙河口边界及周围城区、港湾和海岸线。OPC UA 支持浏览和批量添加同名节点，开发端可打开已配置的 KingHistorian 历史。

## 现场更新

将 `dalian-hmi-opcua-gis-v5-linux-amd64.tar.gz` 拷到麒麟机的 `/kl-query-test`。在现有平台的启动终端按 `Ctrl+C`，等平台和配套 PostgreSQL 退出，再在 root 终端执行：

```bash
cd /opt/dalian-hmi &&
./dalian-unpack-linux-amd64 /kl-query-test/dalian-hmi-opcua-gis-v5-linux-amd64.tar.gz ./dalian-update-v5 &&
bash ./dalian-update-v5/update.sh
```

脚本会备份旧程序与 Web 文件。现有的 `data-pg` 继续作为工程数据目录。如果现场使用 KingHistorian，更新后沿用带网关参数的启动命令。仅使用实时数据时可执行 `runuser -u dalianhmi -- bash /opt/dalian-hmi/dalian-app/start.sh`。完成后在 Chrome 按 `Ctrl+Shift+R` 刷新。更新只需要重新启动本项目进程。

## 离线地图

运行态入口为 `http://127.0.0.1:18080/?view=gis`。打开后直接显示铺满窗口的卫星底图，可拖动、缩放和回到三区。站标、实时浮窗和已绑定的工艺画面跳转沿用现有工程配置。影像瓦片随包提供，缩放至最大详情时使用 10 米级 Sentinel-2 影像。影像日期为 2025-09-29，来源记录在 `gis/dalian-basemap/manifest.json`。

重新制图时用 `ci/build_dalian_basemap.py` 生成瓦片，再用 `ci/stage_dalian_gis.py` 装配进 Web 发行目录。

## 扫描变量

以管理员打开 `http://127.0.0.1:18080/?view=developer`。在「变量管理」点「扫描添加」，或在「采集来源」里点 OPC UA 来源右侧的「扫描变量」。只有一条 OPC UA 来源时，这两个入口会打开窗口并立即扫描。选中需要的条目和目标站点后添加。在「配置」菜单应用采集配置。来源已连接时会开始读取新应用的点位，来源尚未连接时点「连接」开始采集。

扫描使用临时只读连接，每次浏览最多返回 4096 个点。变量值可读时按值识别类型，类型待确认的点可手动选择。

扫描列表显示 OPC UA 浏览路径。批量添加时，重复的默认名称自动加上 NodeId 或编号，用户改过的名称继续按站点校验。扫描结果可能包含 `DeviceProperty` 等设备属性，使用名称或浏览路径筛选需要的业务点位。

## KingHistorian 历史

开发态「外数据 → 数据源管理」显示 KingHistorian 历史网关的配置状态，并可打开自带的历史查询页。网关和只读账号由平台启动环境配置，详见[配置 OPC UA 和 KingHistorian](dalian-linux-deployment.md#4-配置-opc-ua-和-kinghistorian)。

历史页读取 KH 工程的测点目录，使用 OPC UA 点位名称或字符串 NodeId 唯一匹配 KH 测点名称或描述，比较时忽略空格、下划线及大小写。已手动指定的映射优先。匹配不唯一时仍可手动填写 KH 测点 ID。自动匹配供历史查询使用，无需重新应用实时配置。

历史明细、步进采样和分时统计可在原所选范围内翻页。每次查询读取一个有界的时段，翻页保留日期、测点和过滤条件。
