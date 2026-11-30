# 大连市内工程 · 麒麟 Linux 离线部署

适用部署机为麒麟高级服务器操作系统 V10、Linux x86_64。平台业务数据库使用随交付提供的 PostgreSQL 16.16。KingHistorian 单独提供现场历史查询，KingIOServer 提供 OPC UA 实时数据。

## 1. 准备文件

| 文件 | 用途 |
| --- | --- |
| `dalian-unpack-linux-amd64` | Linux 单文件解压工具，支持 `.tar.gz`、`.tgz` 和 `.zip` |
| `postgresql-16.16-linux-x86_64.tar.gz` | PostgreSQL 16.16 运行文件 |
| `dalian-hmi-postgresql-linux-amd64.tar.gz` | 平台服务、离线 Web 和离线地图 |
| `google-chrome-stable_current_x86_64.rpm` | Linux x86_64 Chrome，适用于有桌面环境和相关系统库的浏览器电脑 |
| `GoogleChromeStandaloneEnterprise64.msi` | Windows 64 位 Chrome，适用于用 Windows 电脑操作系统的情况 |

把解压工具、PostgreSQL 和平台包放在同一个普通 Linux 账号可读写的目录。PostgreSQL 需要以普通用户运行。当前若登录的是 `root`，请先通过 `su - 普通用户名` 切换到已有的普通账号，再在该账号的工作目录执行。浏览器安装只需要选择实际用于打开界面的电脑对应的一版。

## 2. 解压 PostgreSQL 和平台

```bash
chmod +x ./dalian-unpack-linux-amd64
./dalian-unpack-linux-amd64 postgresql-16.16-linux-x86_64.tar.gz ./postgresql
./dalian-unpack-linux-amd64 dalian-hmi-postgresql-linux-amd64.tar.gz ./dalian-app
```

解压目标目录以新目录创建。继续部署时保留目录名 `postgresql` 和 `dalian-app`，二者应位于同一级。

## 3. 启动平台

若首次启动就需要查历史，先按下一节设置 KingHistorian 环境变量，再运行以下命令。

```bash
bash ./dalian-app/start.sh
```

首次启动会初始化 `dalian-app/data-pg`，生成专用数据库账号及密码，并在 `127.0.0.1:15432` 启动该工程的 PostgreSQL。平台在 `127.0.0.1:18080` 启动。用 Chrome 打开该地址，创建首个管理员后登录。以后运行同一条启动命令即可。按 `Ctrl+C` 退出本次启动的本项目服务。整个流程无需重启系统。

若从办公电脑打开界面，使用既有 SSH 账号转发端口，再在办公电脑的 Chrome 中打开 `http://127.0.0.1:18080`。

```bash
ssh -N -L 18080:127.0.0.1:18080 <SSH账号>@<部署机地址>
```

Linux 上使用 Chrome 前，可以先用下面的命令检查 RPM 依赖。该命令只检查安装条件。检查通过后使用管理员账号运行 `rpm -Uvh ./google-chrome-stable_current_x86_64.rpm`，并用普通图形会话启动浏览器。若部署机没有图形桌面，可在办公电脑上安装 Chrome。

```bash
rpm -Uvh --test ./google-chrome-stable_current_x86_64.rpm
```

## 4. 配置 OPC UA 和 KingHistorian

在开发工作台添加 OPC UA 来源。若 KingIOServer 和平台部署在同一台机器，使用 `opc.tcp://127.0.0.1:37800`。新增测点时填写来源 ID、NodeId 和数据类型，保存并应用后连接。文林街液位示例为 `ns=2;s=文林街_液位`，类型为 FLOAT。

KingHistorian 使用已授权的只读业务账号。在 root 终端执行以下命令启动平台。地址填写 KingHistorian 业务查询网关，工程 ID 和工程 GUID 可从现场交接记录取得。已经启动的平台先在原终端按 `Ctrl+C` 退出。

```bash
runuser -u dalianhmi -- bash -c '
  set -e
  read -rp "KingHistorian 业务网关地址: " HMI_KH_URL
  read -rp "KingHistorian 工程 ID: " HMI_KH_PROJECT_ID
  read -rp "KingHistorian 工程 GUID: " HMI_KH_PROJECT_GUID
  read -rp "KingHistorian 账号: " HMI_KH_USER
  read -rsp "KingHistorian 密码: " HMI_KH_PASSWORD
  echo
  export HMI_KH_URL HMI_KH_PROJECT_ID HMI_KH_PROJECT_GUID HMI_KH_USER HMI_KH_PASSWORD
  exec bash /opt/dalian-hmi/dalian-app/start.sh
'
```

开发态从「外数据 → KingHistorian 历史」打开，运行态从「历史 → KingHistorian 历史」打开。v5 自动关联名称或字符串 NodeId 唯一匹配的 OPC UA 测点，现有手填绑定优先。重名或未匹配时，可在「变量管理」填写 KingHistorian 测点 ID。交接记录中文林街液位的测点 ID 为 `576460752303423511`。明细、步进采样和分时统计都可按原查询条件翻页。启动参数只对本次进程有效。

## 数据目录

`dalian-app/data-pg` 保存整个项目的 PostgreSQL 数据目录、数据库配置、账号和项目对象文件。后续升级应保留这一个目录。首次部署数据总览和外部数据入口可用，工艺画面、测点、站点及业务绑定按现场清单配置。发布包包含应用和依赖，现场数据及现场账号通过部署流程录入。
