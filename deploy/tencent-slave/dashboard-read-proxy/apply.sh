#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

if (( EUID != 0 )); then
    echo '请使用 sudo bash apply.sh 运行。' >&2
    exit 1
fi
if (( $# > 1 )); then
    echo '用法：sudo bash apply.sh [现有站点配置文件的绝对路径]' >&2
    exit 2
fi

script_dir="$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
source_file="$script_dir/api.flystarai.com.conf"
if [[ ! -s "$source_file" ]]; then
    echo '请把 api.flystarai.com.conf 和 apply.sh 放在同一个目录。' >&2
    exit 1
fi

# Validate the baseline and inspect only paths, not the full configuration.
nginx -t
active_site_paths="$(nginx -T 2>/dev/null | awk '
    /^# configuration file / {
        file = $0
        sub(/^# configuration file /, "", file)
        sub(/:$/, "", file)
    }
    /^[[:space:]]*server_name[[:space:]]+api[.]flystarai[.]com[[:space:]]*;/ { print file }
' | sort -u)"
mapfile -t site_paths <<< "$active_site_paths"
if [[ -z "$active_site_paths" ]] || (( ${#site_paths[@]} != 1 )); then
    printf '无法唯一定位现有站点配置，未做修改。匹配结果：\n%s\n' "$active_site_paths" >&2
    exit 1
fi

# Resolve sites-enabled symlinks so both replacement and backup use the file.
target_file="$(readlink -f -- "${1:-${site_paths[0]}}")"
active_file="$(readlink -f -- "${site_paths[0]}")"
if [[ ! -f "$target_file" || "$target_file" != "$active_file" || "$target_file" -ef "$source_file" ]]; then
    echo '目标必须是 Nginx 当前加载的 api.flystarai.com 站点文件，且不能是待上传文件。' >&2
    exit 1
fi
if grep -Eq '^[[:space:]]*(http|events|stream|mail)[[:space:]]*\{' "$target_file" ||
    awk '/^[[:space:]]*server_name[[:space:]]/ {
        sub(/[[:space:]]*#.*/, "")
        if ($0 !~ /^[[:space:]]*server_name[[:space:]]+api[.]flystarai[.]com[[:space:]]*;[[:space:]]*$/) other = 1
    } END { exit !other }' "$target_file"; then
    echo '目标包含全局配置或其他站点，不能整份替换；未做修改。' >&2
    exit 1
fi

ca_bundle=''
for candidate in /etc/ssl/certs/ca-certificates.crt /etc/pki/tls/certs/ca-bundle.crt /etc/ssl/ca-bundle.pem; do
    if [[ -s "$candidate" && -r "$candidate" ]]; then
        ca_bundle="$candidate"
        break
    fi
done
if [[ -z "$ca_bundle" ]]; then
    echo '未找到系统 CA 证书包。请安装 ca-certificates 后重试，未做修改。' >&2
    exit 1
fi

staged_file="$(mktemp /tmp/new-api-dashboard-read.XXXXXXXX)"
backup_file=''
needs_restore=0
cleanup() {
    result=$?
    trap - EXIT
    if (( needs_restore )); then
        echo '应用未完成，正在恢复原配置……' >&2
        if cp -p -- "$backup_file" "$target_file" && nginx -t && nginx -s reload; then
            echo '原配置已恢复并重载。' >&2
        else
            printf '自动恢复未完成，请保留并使用此备份处理：%s\n' "$backup_file" >&2
            result=1
        fi
    fi
    rm -f -- "$staged_file"
    exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

sed "s|/etc/ssl/certs/ca-certificates.crt|$ca_bundle|g" "$source_file" > "$staged_file"
backup_dir=/var/backups/new-api-dashboard-read-proxy
mkdir -p -- "$backup_dir"
chmod 700 -- "$backup_dir"
backup_file="$(mktemp "$backup_dir/api.flystarai.com.conf.$(date +%Y%m%d-%H%M%S).XXXXXXXX")"
cp -p -- "$target_file" "$backup_file"
printf '站点：%s\n备份：%s\nCA：%s\n' "$target_file" "$backup_file" "$ca_bundle"

needs_restore=1
cp -- "$staged_file" "$target_file"
nginx -t
nginx -s reload
needs_restore=0

echo '配置检查通过，已发送 Nginx 平滑重载信号。'
echo '请保存下面的回退命令：'
printf 'sudo cp -p -- %q %q && sudo nginx -t && sudo nginx -s reload\n' "$backup_file" "$target_file"
echo '刷新国内网页的日志和统计页面后，查看分流耗时：'
echo 'sudo tail -n 20 /var/log/nginx/new-api-dashboard-read-access.log'
