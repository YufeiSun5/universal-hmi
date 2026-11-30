# 大连市内工程 · Linux 部署

部署目标为麒麟高级服务器操作系统 V10（Halberd）、Linux x86_64。交付包包含静态链接的 Go 后端、离线 Flutter Web 和 GIS 资源。首次启动使用独立数据目录，工艺画面、站点、数据总览行和外部数据连接从空配置开始。数据总览、外部数据及工艺画面编辑入口均可继续配置。

## 安装与首次启动

```bash
sha256sum -c dalian-hmi-linux-amd64.tar.gz.sha256
tar -xzf dalian-hmi-linux-amd64.tar.gz
cd dalian-hmi-linux-amd64
./universal-hmi-server \
  --listen 127.0.0.1:18080 \
  --public-origin http://127.0.0.1:18080 \
  --identity --identity-local-setup \
  --data-dir ./data --web-dir ./web
```

在本机浏览器打开 `http://127.0.0.1:18080`，创建首个管理员后登录。若在办公电脑上访问，可使用现场已有的 SSH 账号建立端口转发。

```bash
ssh -N -L 18080:127.0.0.1:18080 <SSH账号>@<部署机地址>
```

保持终端运行并在办公电脑打开同一回环地址。工程数据、账户和保存的业务配置位于 `./data`。后续换程序和 Web 资源时，使用同一个数据目录。服务启动探针可用 `curl -fsS http://127.0.0.1:18080/health` 检查。

## OPC UA 实时

在开发工作台添加采集来源，选择 OPC UA，填入同机端点 `opc.tcp://127.0.0.1:37800`。添加站点和点位，点位选择 OPC UA，填写来源 ID、NodeId 和数据类型。保存后点击「应用配置」，再连接采集来源。文林街液位的现场样点可采用 `ns=2;s=文林街_液位`，类型为 FLOAT。站点坐标、其他 NodeId 及总览字段按现场清单录入。

本轮以约一秒为周期分批读取已应用的 NodeId，支持现场验证的 Anonymous、None/None 端点。运行态保留时间戳并区分好质量、坏质量和断线。点位采集只读。

## KingHistorian 历史

给服务进程设置以下环境变量后启动。使用已获授权的只读业务账号，密码由进程管理器或交互输入提供。

```bash
export HMI_KH_URL='http://127.0.0.1:8686'
read -rp 'KingHistorian 账号: ' HMI_KH_USER
read -rsp 'KingHistorian 密码: ' HMI_KH_PASSWORD
printf '\n'
read -rp '工程 ID: ' HMI_KH_PROJECT_ID
read -rp '工程 GUID: ' HMI_KH_PROJECT_GUID
export HMI_KH_USER HMI_KH_PASSWORD HMI_KH_PROJECT_ID HMI_KH_PROJECT_GUID
```

在 OPC UA 点位配置里填入对应的「KingHistorian 测点 ID」。交接资料中文林街液位的测点 ID 是 `576460752303423511`。运行端从「历史」目录打开「KingHistorian 历史」，可查明细、步进和分时统计。明细可按质量和数值范围筛选。时间输入与显示为北京时间。KingHistorian 数值使用数据库原始值，点位实时倍率和偏移仅用于实时采集。普通用户须有该历史页面权限以及测点所属站点权限。

曲线采用步进采样。原厂趋势采样仍待供货商处理。当前验证覆盖本地 OPC UA 服务、模拟 KingHistorian 网关以及 Ubuntu/WSL 上的 Linux x86_64 包启动。麒麟实体机和现场正式只读账号需要上线联调。
