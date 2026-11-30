#!/bin/bash
set -euo pipefail
umask 077

if (( EUID == 0 )); then
    echo '请切换到普通 Linux 用户后启动。PostgreSQL 需要普通用户运行。' >&2
    exit 1
fi

app_home=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
pg_home=${DALIAN_PG_HOME:-"$app_home/../postgresql"}
pg_home=$(cd -- "$pg_home" && pwd -P)
pg_port=${DALIAN_PG_PORT:-15432}
http_port=${DALIAN_HTTP_PORT:-18080}
for port in "$pg_port" "$http_port"; do
    if [[ ! $port =~ ^[1-9][0-9]{0,4}$ ]] || (( port > 65535 )); then
        echo "端口无效：$port" >&2
        exit 1
    fi
done
if [[ $pg_port == "$http_port" ]]; then
    echo 'PostgreSQL 和平台须使用不同端口。' >&2
    exit 1
fi

pg_bin="$pg_home/bin"
pg_command() {
    LD_LIBRARY_PATH="$pg_home/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}" "$@"
}
for executable in "$pg_bin/initdb" "$pg_bin/pg_ctl" "$pg_bin/psql" "$pg_bin/createdb" "$app_home/universal-hmi-server"; do
    if [[ ! -x $executable ]]; then
        echo "找不到可执行文件：$executable" >&2
        exit 1
    fi
done

data="$app_home/data-pg"
pg_data="$data/postgres"
admin_pw_file="$data/postgres-admin.password"
app_pw_file="$data/postgres-app.password"
db_config="$data/database.json"
mkdir -p -- "$data"
chmod 700 "$data"

make_password() {
    local file=$1 secret tmp
    if [[ -s $file ]]; then
        return
    fi
    if [[ -f $pg_data/PG_VERSION ]]; then
        echo "已初始化的 PostgreSQL 缺少密码文件：$file" >&2
        exit 1
    fi
    secret=$(od -An -N24 -tx1 /dev/urandom | tr -d '[:space:]')
    if [[ ! $secret =~ ^[0-9a-f]{48}$ ]]; then
        echo '生成数据库密码失败。' >&2
        exit 1
    fi
    tmp=$(mktemp "$file.XXXXXXXX")
    printf '%s\n' "$secret" >"$tmp"
    mv -- "$tmp" "$file"
}

make_password "$admin_pw_file"
make_password "$app_pw_file"
admin_pw=$(<"$admin_pw_file")
app_pw=$(<"$app_pw_file")
if [[ ! $admin_pw =~ ^[0-9a-f]{48}$ || ! $app_pw =~ ^[0-9a-f]{48}$ ]]; then
    echo '数据库密码文件内容有误。' >&2
    exit 1
fi

if [[ ! -f $pg_data/PG_VERSION ]]; then
    pg_command "$pg_bin/initdb" -D "$pg_data" -U dalian_owner --pwfile="$admin_pw_file" \
        --auth=scram-sha-256 --encoding=UTF8 --locale=C
fi

pg_started=false
app_pid=
cleanup() {
    if [[ -n $app_pid ]] && kill -0 "$app_pid" 2>/dev/null; then
        kill -TERM "$app_pid"
        wait "$app_pid" || true
    fi
    if [[ $pg_started == true ]]; then
        pg_command "$pg_bin/pg_ctl" -D "$pg_data" -m fast -w stop || true
    fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

pg_command "$pg_bin/pg_ctl" -D "$pg_data" -l "$data/postgres.log" \
    -o "-h 127.0.0.1 -p $pg_port -c unix_socket_directories=" -w start
pg_started=true

psql_admin() {
    PGPASSWORD=$admin_pw pg_command "$pg_bin/psql" -X -v ON_ERROR_STOP=1 \
        -h 127.0.0.1 -p "$pg_port" -U dalian_owner -d postgres "$@"
}

if [[ $(psql_admin -Atc "SELECT 1 FROM pg_roles WHERE rolname = 'dalian_app'") != 1 ]]; then
    printf 'CREATE ROLE dalian_app LOGIN PASSWORD %s;\n' "'$app_pw'" | psql_admin >/dev/null
fi
if [[ $(psql_admin -Atc "SELECT 1 FROM pg_database WHERE datname = 'dalian_hmi'") != 1 ]]; then
    PGPASSWORD=$admin_pw pg_command "$pg_bin/createdb" -h 127.0.0.1 -p "$pg_port" \
        -U dalian_owner -O dalian_app dalian_hmi
fi

config_tmp=$(mktemp "$db_config.XXXXXXXX")
printf '{"dsn":"postgres://dalian_app:%s@127.0.0.1:%s/dalian_hmi?sslmode=disable"}\n' \
    "$app_pw" "$pg_port" >"$config_tmp"
mv -- "$config_tmp" "$db_config"

origin="http://127.0.0.1:$http_port"
echo "大连市内工程访问地址：$origin"
"$app_home/universal-hmi-server" --listen "127.0.0.1:$http_port" --public-origin "$origin" \
    --identity --identity-local-setup --data-dir "$data" --web-dir "$app_home/web" \
    --database-config "$db_config" &
app_pid=$!
wait "$app_pid"
