#!/bin/bash
set -euo pipefail
umask 022

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
app_dir=$(cd -- "${1:-/opt/dalian-hmi/dalian-app}" && pwd -P)
if [[ ! -f $app_dir/start.sh || ! -x $app_dir/universal-hmi-server || ! -d $app_dir/web ||
      ! -x $source_dir/universal-hmi-server || ! -s $source_dir/web/gis/flat-map.js ]]; then
    echo '请传入已安装的平台目录，并完整解压更新包。' >&2
    exit 1
fi

pidfile="$app_dir/data-pg/postgres/postmaster.pid"
if [[ -s $pidfile ]] && read -r pid <"$pidfile" && [[ $pid =~ ^[1-9][0-9]*$ ]] &&
   kill -0 "$pid" 2>/dev/null; then
    echo '请在本项目的启动终端按 Ctrl+C，等待平台和配套数据库退出后再更新。' >&2
    exit 1
fi

work=$(mktemp -d "$app_dir/.update.XXXXXXXX")
backup=$(mktemp -d "$app_dir/.rollback.XXXXXXXX")
finished=false
cleanup() {
    if [[ $finished == false ]]; then
        for item in universal-hmi-server web; do
            if [[ -e $backup/$item ]]; then
                if [[ -e $app_dir/$item ]]; then
                    mv -- "$app_dir/$item" "$work/failed-$item"
                fi
                mv -- "$backup/$item" "$app_dir/$item"
            fi
        done
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

install -m 0755 -- "$source_dir/universal-hmi-server" "$work/universal-hmi-server"
cp -a -- "$source_dir/web" "$work/web"
for item in universal-hmi-server web; do
    mv -- "$app_dir/$item" "$backup/$item"
    mv -- "$work/$item" "$app_dir/$item"
done
finished=true
echo "更新完成。旧程序和 Web 文件备份在 $backup"
