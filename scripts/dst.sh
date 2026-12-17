#!/usr/bin/env bash
# DST 饥荒联机版服务器管理脚本
#   Author : Charles

set -euo pipefail

# 游戏运行账号
readonly CHARLES_USER="${CHARLES_USER:-charles}"
readonly CHARLES_PASS="${CHARLES_PASS:-charles666}"

# DST、SteamCMD 和存档目录
readonly DST_ROOT="$HOME/dst"
readonly DST_BIN="$DST_ROOT/bin/dontstarve_dedicated_server_nullrenderer"
readonly STEAMCMD_DIR="$HOME/steamcmd"
readonly STEAMCMD_TAR_URL="https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz"
readonly DST_KLEI_DIR="$HOME/.klei/DoNotStarveTogether"

# 初始化存档时从仓库下载模板，科雷令牌由平台传入。
readonly GIT_REPO_URL="https://gitee.com/Charles-JCH/dst-archive.git"
readonly DST_TOKEN="${DST_TOKEN:-}"

# 槽位 1 使用以下基础端口，后续槽位按固定步长递增。
readonly DST_MASTER_PORT=10999
readonly DST_CAVE_PORT=10998
readonly DST_SLOT_COUNT=5
readonly DST_PORT_STEP=10
readonly DST_SHARD_PORT=10888
readonly DST_MASTER_STEAM_PORT=27018
readonly DST_MASTER_AUTH_PORT=8768
readonly DST_CAVE_STEAM_PORT=27017
readonly DST_CAVE_AUTH_PORT=8767

# 手动运行脚本时使用的更新地址
readonly SCRIPT_UPDATE_URL="https://gitee.com/Charles-JCH/dst/raw/master/dst.sh"

# 日志颜色
readonly C_RED="\033[1;31m"
readonly C_GREEN="\033[1;32m"
readonly C_YELLOW="\033[1;33m"
readonly C_RESET="\033[0m"

# 输出操作进度。
info()  { printf "${C_GREEN}[%s] [INFO]${C_RESET} %s\n" "$(date '+%F %T')" "$*"; }

# 输出操作警告。
warn()  { printf "${C_YELLOW}[%s] [WARN]${C_RESET} %s\n" "$(date '+%F %T')" "$*"; }

# 输出错误信息，由调用方决定是否继续。
error() { printf "${C_RED}[%s] [ERROR]${C_RESET} %s\n" "$(date '+%F %T')" "$*" >&2; }

# 报告错误并终止当前任务。
die()   { error "$*"; exit 1; }

# 自动更新软件包索引或安装依赖，期间暂停 needrestart，防止 Agent 重启中断部署。
apt_get() { sudo NEEDRESTART_SUSPEND=1 DEBIAN_FRONTEND=noninteractive apt-get "$@"; }

# 检查并更新本地管理脚本。
auto_update_script() {
    info "正在检查脚本是否有新版本..."

    # 定位当前脚本，更新时覆盖原文件。
    local script_abs_path
    script_abs_path=$(readlink -f "$0" 2>/dev/null || realpath "$0" 2>/dev/null || echo "$0")

    # 距上次检查不足 24 小时，跳过本次更新。
    local update_marker="/tmp/dst_script_last_check.marker"
    if [[ -f "$update_marker" ]] && find "$update_marker" -mmin -1440 | grep -q .; then
        info "距离上次检查未超过 24 小时，跳过更新检查"
        return 0
    fi

    # 先将远端脚本下载到临时文件。
    local tmp_file="/tmp/dst_script_update_$$.sh"

    if curl -sL --connect-timeout 3 -m 5 -o "$tmp_file" "$SCRIPT_UPDATE_URL"; then

        # 记录本次检查时间。
        touch "$update_marker"

        # 检查脚本头和语法，避免用无效文件覆盖本地脚本。
        if grep -q "^#!/usr/bin/env bash" "$tmp_file" && bash -n "$tmp_file" 2>/dev/null; then

            # 仅在内容有变化时替换本地脚本。
            if ! cmp -s "$script_abs_path" "$tmp_file"; then
                info "发现新版本，正在自动热更新..."

                if cp "$tmp_file" "$script_abs_path" && chmod +x "$script_abs_path"; then
                    rm -f "$tmp_file"
                    info "脚本更新成功！正在重新载入..."
                    # 用新版脚本继续执行用户原先请求的操作。
                    exec bash "$script_abs_path" "$@"
                else
                    error "覆盖脚本文件失败，请检查文件权限"
                    rm -f "$tmp_file"
                fi
            else
                rm -f "$tmp_file"
            fi
        else
            warn "新脚本不合法或存在语法错误，取消更新"
            rm -f "$tmp_file"
        fi
    else
        warn "连接更新源超时，跳过脚本更新"
    fi
}

# 检查系统是否为 Ubuntu，不支持时终止部署。
check_os_version() {
    info "检查系统版本..."

    if [[ ! -f /etc/os-release ]]; then
        die "无法识别当前系统: /etc/os-release 不存在"
    fi

    # 读取发行版标识和系统名称。
    local ID PRETTY_NAME
    source /etc/os-release

    if [[ "${ID:-}" != "ubuntu" ]]; then
        die "当前系统为 ${PRETTY_NAME:-未知}，为保证稳定性，此脚本仅支持 Ubuntu(推荐 Ubuntu 22.04 LTS)"
    fi

    info "系统检测通过: ${PRETTY_NAME}"
}

# 创建游戏用户并配置免密 sudo，后续操作统一由游戏用户执行。
bootstrap_user() {
    # 已切换到游戏用户时跳过账号配置。
    [[ "$(whoami)" == "$CHARLES_USER" ]] && return 0

    # 系统缺少 sudo 时，由 root 安装。
    if ! command -v sudo &>/dev/null; then
        if [[ "$(id -u)" -eq 0 ]]; then
            info "系统未安装 sudo，正在以 root 身份安装..."
            apt-get update
            apt-get install -y sudo
        else
            die "系统未安装 sudo 且当前非 root 用户，无法继续，请使用 root 用户登录服务器部署"
        fi
    fi

    # 仅在首次创建游戏用户时设置密码。
    if ! id "$CHARLES_USER" &>/dev/null; then
        info "创建用户 $CHARLES_USER..."
        sudo useradd -m -s /bin/bash "$CHARLES_USER"
        echo "$CHARLES_USER:$CHARLES_PASS" | sudo chpasswd
    fi

    # 为游戏用户单独配置免密 sudo，保留已有配置。
    local sudoers_file="/etc/sudoers.d/$CHARLES_USER"
    if [[ ! -f "$sudoers_file" ]]; then
        info "配置 sudo 免密权限"
        
        # 生成临时权限规则，校验通过后再写入系统。
        local tmp_sudoers="/tmp/sudoers_${CHARLES_USER}_$$"
        echo "$CHARLES_USER ALL=(ALL) NOPASSWD:ALL" > "$tmp_sudoers"

        sudo mkdir -p /etc/sudoers.d

        if sudo visudo -cf "$tmp_sudoers" &>/dev/null; then
            sudo cp "$tmp_sudoers" "$sudoers_file"
            sudo chmod 0440 "$sudoers_file"
            info "sudo 免密配置成功！"
        else
            error "sudoers 语法校验失败，拒绝写入！"
            rm -f "$tmp_sudoers"
            exit 1
        fi

        rm -f "$tmp_sudoers"
    fi

    # 将脚本复制到游戏用户的主目录，并授予执行权限。
    local script_name
    script_name=$(basename "$0")
    local script_path
    script_path=$(readlink -f "$0" 2>/dev/null || realpath "$0" 2>/dev/null || echo "$0")
    local target_script="/home/$CHARLES_USER/$script_name"
    
    sudo cp "$script_path" "$target_script"
    sudo chown "$CHARLES_USER:$CHARLES_USER" "$target_script"
    sudo chmod +x "$target_script"

    info "切换用户 $CHARLES_USER 重新执行..."
    # 切换用户后继续原任务，保留科雷令牌和脚本更新设置。
    exec sudo -H -E -u "$CHARLES_USER" bash "$target_script" "$@"
}

# 配置 SSH 和所有存档槽位的防火墙规则。
configure_firewall() {
    info "检查防火墙配置..."

    info "配置 1～${DST_SLOT_COUNT} 槽位的防火墙端口..."

    # 汇总地面和洞穴各自的游戏端口、Steam 服务端口和认证端口。
    local slot offset base port
    local bases=(
        "$DST_MASTER_PORT"
        "$DST_CAVE_PORT"
        "$DST_MASTER_STEAM_PORT"
        "$DST_MASTER_AUTH_PORT"
        "$DST_CAVE_STEAM_PORT"
        "$DST_CAVE_AUTH_PORT"
    )

    # 未安装 UFW 时，逐个列出需要手动放行的端口。
    if ! command -v ufw &>/dev/null; then
        for ((slot = 1; slot <= DST_SLOT_COUNT; slot++)); do
            offset=$(( (slot - 1) * DST_PORT_STEP ))
            for base in "${bases[@]}"; do
                warn "未检测到 ufw，请手动开放槽位 ${slot} UDP 端口: $((base + offset))"
            done
        done
        return 0
    fi

    # UFW 未启用时只添加规则，是否启用由用户决定。
    if ! sudo ufw status | grep -q "Status: active"; then
        warn "ufw 未启用，如遇连接问题请执行: sudo ufw enable"
    fi

    # 放行默认 SSH 端口，保留远程管理通道。
    sudo ufw allow 22/tcp >/dev/null
    info "已放行端口 22/tcp"

    # 按槽位计算实际端口，逐一放行 UDP 流量。
    for ((slot = 1; slot <= DST_SLOT_COUNT; slot++)); do
        offset=$(( (slot - 1) * DST_PORT_STEP ))

        for base in "${bases[@]}"; do
            port=$((base + offset))
            sudo ufw allow "$port/udp" >/dev/null
        done

        info "槽位 ${slot} UDP 端口已放行"
    done

    info "防火墙配置完成！"
}

# 安装用于下载和更新 DST 服务端的 SteamCMD。
install_steamcmd() {
    # 检测到 SteamCMD 时跳过安装。
    [[ -f "$STEAMCMD_DIR/steamcmd.sh" ]] && return 0

    # 补齐 SteamCMD 依赖的 32 位运行库。
    if ! dpkg -s lib32gcc-s1 &>/dev/null; then
        info "检测到系统缺失 32 位支持，正在安装 SteamCMD 必备依赖..."
        apt_get install -y lib32gcc-s1 || {
            apt_get update
            apt_get install -y lib32gcc-s1 || warn "依赖库安装失败，SteamCMD 启动可能会报错！"
        }
    fi

    # 创建安装目录，清理上次遗留的安装包。
    mkdir -p "$STEAMCMD_DIR"

    local tmp_file="/tmp/steamcmd_linux.tar.gz"

    rm -f "$tmp_file"

    # 下载 SteamCMD，失败后间隔 3 秒重试，最多尝试 3 次。
    local success=0
    local max_attempts=3
    for (( i = 1; i <= max_attempts; i++ )); do
        info "下载 SteamCMD ($i/${max_attempts})..."

        if wget -c -O "$tmp_file" -q "$STEAMCMD_TAR_URL"; then
            success=1
            break
        fi

        warn "连接 Steam 超时，3 秒后重试..."
        sleep 3
    done

    if [[ $success -eq 0 ]]; then
        rm -f "$tmp_file"
        die "SteamCMD 下载失败，请检查能否连接 Steam 服务器"
    fi

    # 解压到安装目录并清理下载包。
    info "下载完成，正在解压..."
    if ! tar -xzf "$tmp_file" -C "$STEAMCMD_DIR"; then
        rm -f "$tmp_file"
        die "解压 SteamCMD 失败，压缩包可能已损坏"
    fi

    rm -f "$tmp_file"
    info "SteamCMD 安装成功！"
}

# 通过 SteamCMD 安装或更新 DST 服务端，最多尝试 5 次。
update_dst_with_retry() {
    [[ -f "$STEAMCMD_DIR/steamcmd.sh" ]] || die "SteamCMD 未找到，无法更新"

    local max_attempts=5
    for ((i = 1; i <= max_attempts; i++)); do
        info "下载/更新 DST 服务端 (${i}/${max_attempts})..."

        local steam_status=0

        # 匿名登录 Steam，更新 DST 专用服务器（应用 ID 343050）并校验文件。
        if "$STEAMCMD_DIR/steamcmd.sh" \
            +force_install_dir "$DST_ROOT" \
            +login anonymous \
            +app_info_update 1 \
            +app_update 343050 validate \
            +quit; then
            steam_status=0
        else
            steam_status=$?
        fi

        # 确认 SteamCMD 更新成功且服务端程序存在后，修复 Steam 依赖库。
        if [[ $steam_status -eq 0 ]] && [[ -f "$DST_BIN" ]]; then
            info "DST 服务端校验并更新成功！"
            fix_dst_libs
            return 0
        fi

        warn "连接 Steam 超时，5 秒后重试..."

        # 更新失败后清理 Steam 应用缓存，等待 5 秒再试。
        info "清理 SteamCMD 缓存目录"
        rm -rf "$STEAMCMD_DIR/appcache"

        sleep 5
    done

    die "下载失败，请检查能否连接 Steam 服务器"
}

# 补齐服务端下载模组所需的 Steam 运行库。
fix_dst_libs() {
    # 为 32 位服务端复制根目录下的运行库。
    mkdir -p "$DST_ROOT/bin/lib32"
    if [[ -f "$DST_ROOT/steamclient.so" ]]; then
        if cp -f "$DST_ROOT/steamclient.so" "$DST_ROOT/bin/lib32/"; then
            info "已修复 32 位 Steam 依赖库"
        else
            warn "复制 32 位 Steam 依赖库失败，模组下载可能失败"
        fi
    fi

    # 为 64 位服务端复制 linux64 目录下的运行库。
    mkdir -p "$DST_ROOT/bin64/lib64"
    if [[ -f "$DST_ROOT/linux64/steamclient.so" ]]; then
        if cp -f "$DST_ROOT/linux64/steamclient.so" "$DST_ROOT/bin64/lib64/"; then
            info "已修复 64 位 Steam 依赖库"
        else
            warn "复制 64 位 Steam 依赖库失败，模组下载可能失败"
        fi
    fi
}

# 部署游戏环境，依次安装系统依赖、SteamCMD 和 DST 服务端。
install_env() {
    # 部署标记和服务端程序都存在时，跳过重复部署。
    local deploy_marker="$DST_ROOT/.deploy_complete"
    if [[ -f "$deploy_marker" && -f "$DST_BIN" ]]; then
        info "环境已部署完成，无需重复部署"
        return 0
    fi
    rm -f "$deploy_marker"

    # 清空上一次的部署日志。
    local deploy_log="$HOME/deploy.log"

    : > "$deploy_log"

    # 保存原有日志输出位置，部署完成后恢复。
    exec 3>&1 4>&2

    # 实时输出部署进度，同时将完整日志写入 deploy.log。
    exec > >(tee -a "$deploy_log") 2>&1

    info "检测到新环境，开始自动部署..."

    info "[1/3] 安装系统依赖..."
    # 系统更新时跳过 Agent 的自动重启，避免中断正在执行的任务。
    sudo mkdir -p /etc/needrestart/conf.d
    sudo tee /etc/needrestart/conf.d/dst.conf >/dev/null <<'EOF'
$nrconf{restart} = 'a';
$nrconf{kernelhints} = -1;
$nrconf{verbosity} = 0;
$nrconf{override_rc}{qr(^dst-agent\.service$)} = 0;
EOF

    # 启用 multiverse 软件源和 32 位软件包支持，刷新软件包列表。
    command -v add-apt-repository &>/dev/null || apt_get install -y software-properties-common
    sudo add-apt-repository multiverse -y
    sudo dpkg --add-architecture i386
    apt_get update || true

    # 安装游戏运行库、下载工具和后台会话管理工具。
    apt_get install -y --no-install-recommends \
        libstdc++6:i386 \
        libgcc-s1:i386 \
        libcurl4-gnutls-dev:i386 \
        jq \
        ufw wget curl git screen ca-certificates

    # 为所有存档槽位配置防火墙。
    configure_firewall

    info "[2/3] 安装 SteamCMD..."
    install_steamcmd

    info "[3/3] 下载/更新 DST 服务端..."
    update_dst_with_retry

    # 所有部署步骤完成后再写入标记，方便失败后重新部署。
    touch "$deploy_marker"
    info "环境部署完成！"

    # 恢复原来的输出位置，后续操作不再写入部署日志。
    exec 1>&3 2>&4
    exec 3>&- 4>&-
}

# 检查指定槽位的地面或洞穴会话是否仍在运行。
is_running() { 
    screen -list | grep -E -q "\.${1}[[:space:]]"
}

# 跟踪启动日志，确认地面与洞穴已建立连接。
wait_for_startup() {
    local log_file="$1"
    local screen_name="$2"
    local timeout=10
    local count=0

    info "监视服务器启动状态..."

    # 等待首条启动日志，最多 10 秒。地面提前退出时输出错误日志。
    while (( count < timeout )); do
        if ! is_running "$screen_name"; then
            cat "$log_file" 2>/dev/null || true
            die "进程 $screen_name 意外退出，可能原因: 端口冲突 / Token 无效 / Mod 配置错误"
        fi
        [[ -s "$log_file" ]] && break
        sleep 1
        (( ++count ))
    done

    [[ ! -s "$log_file" ]] && die "启动异常: ${timeout}s 内未检测到日志输出"

    info "日志已加载，等待世界生成（最大等待 180 秒）..."

    local startup_success=0

    # 从头读取并持续跟踪日志，最多等待 180 秒出现连接成功标志。
    while IFS= read -r line; do
        echo "$line"
        if echo "$line" | grep -q "is now connected"; then
            info "服务器启动成功！"
            startup_success=1
            break
        fi
    done < <(timeout 180 tail -n +1 -f "$log_file" 2>/dev/null)

    if [[ $startup_success -eq 1 ]]; then
        return 0
    else
        # 未检测到连接成功标志时，区分地面异常退出和启动超时。
        if ! is_running "$screen_name"; then
            die "服务器在启动过程中意外崩溃退出，请检查上述日志"
        else
            die "启动超时：180 秒内未检测到世界生成成功的信号 (is now connected)"
        fi
    fi
}

# 修改配置文件中已有的端口设置。
set_ini_port() {
    local file="$1"
    local key="$2"
    local port="$3"

    # 检查模板文件和端口项是否齐全，缺失时中止配置。
    [[ -f "$file" ]] || die "配置文件不存在: $file"

    if ! grep -Eq "^[[:space:]]*${key}[[:space:]]*=" "$file"; then
        die "配置文件缺少端口设置 ${key}: $file"
    fi

    sed -i -E \
        "s/^[[:space:]]*${key}[[:space:]]*=.*$/${key} = ${port}/" \
        "$file"
}

# 按槽位分配独立端口，避免多个存档同时运行时发生冲突。
configure_cluster_ports() {
    local slot="$1"
    local cluster_dir="$DST_KLEI_DIR/Cluster_${slot}"
    local offset=$(( (slot - 1) * DST_PORT_STEP ))

    # 设置地面与洞穴之间的分片通信端口。
    set_ini_port "$cluster_dir/cluster.ini" \
        master_port "$((DST_SHARD_PORT + offset))"

    # 设置地面的游戏端口、Steam 服务端口和认证端口。
    set_ini_port "$cluster_dir/Master/server.ini" \
        server_port "$((DST_MASTER_PORT + offset))"
    set_ini_port "$cluster_dir/Master/server.ini" \
        master_server_port "$((DST_MASTER_STEAM_PORT + offset))"
    set_ini_port "$cluster_dir/Master/server.ini" \
        authentication_port "$((DST_MASTER_AUTH_PORT + offset))"

    # 为洞穴配置另一组端口。
    set_ini_port "$cluster_dir/Caves/server.ini" \
        server_port "$((DST_CAVE_PORT + offset))"
    set_ini_port "$cluster_dir/Caves/server.ini" \
        master_server_port "$((DST_CAVE_STEAM_PORT + offset))"
    set_ini_port "$cluster_dir/Caves/server.ini" \
        authentication_port "$((DST_CAVE_AUTH_PORT + offset))"

    info "Cluster_${slot} 端口配置完成: 地面 $((DST_MASTER_PORT + offset))，洞穴 $((DST_CAVE_PORT + offset))，分片 $((DST_SHARD_PORT + offset))"
}

# 用默认模板重建指定槽位的存档，并配置端口和科雷令牌。
init_cluster() {
    local slot="${1:-1}"
    local token="${2:-$DST_TOKEN}"

    # 确认槽位在 1～5 之间、已提供科雷令牌，且地面与洞穴均已停止。
    [[ "$slot" =~ ^[1-5]$ ]] || die "存档槽位只能是 1～5"
    [[ -n "$token" ]] || die "缺少科雷令牌：请传入第二个参数或设置 DST_TOKEN"
    if is_running "master${slot}" || is_running "caves${slot}"; then
        die "Cluster_${slot} 正在运行，请先停止后再初始化"
    fi
    local cluster_dir="$DST_KLEI_DIR/Cluster_${slot}"

    # 删除原存档和启动日志。下载模板失败时，原存档也无法恢复。
    if [[ -d "$cluster_dir" ]]; then
        warn "清理已有存档 Cluster_${slot}..."
        rm -rf "$cluster_dir"
        rm -f "$HOME/cluster${slot}.log"
    fi

    # 下载最新存档模板，失败时清理残留文件。
    info "正在拉取默认存档..."
    mkdir -p "$DST_KLEI_DIR"
    if ! git clone --depth 1 "$GIT_REPO_URL" "$cluster_dir"; then
        error "拉取默认存档失败！请检查服务器网络能否访问 $GIT_REPO_URL"
        rm -rf "$cluster_dir"
        exit 1
    fi

    # 移除仓库信息和模板中的存档进度，让游戏首次启动时生成新世界。
    rm -rf "$cluster_dir/.git"
    rm -rf "$cluster_dir/Master/save"
    rm -rf "$cluster_dir/Caves/save"

    # 按当前槽位重新分配端口。
    configure_cluster_ports "$slot"

    # 将科雷令牌写入存档，供服务端启动时认证。
    info "写入 Cluster Token"
    echo "$token" > "$cluster_dir/cluster_token.txt"

    info "存档 Cluster_${slot} 初始化完成！"
}

# 启动指定存档的地面和洞穴，并确认两个分片连接成功。
start_server() {
    local slot="${1:-1}"
    local log_file="$HOME/cluster${slot}.log"
    local cluster_dir="$DST_KLEI_DIR/Cluster_${slot}"

    # 确认当前槽位已初始化。
    if [[ ! -d "$cluster_dir" ]]; then
        die "存档 Cluster_${slot} 不存在，请先执行 init 命令初始化存档"
    fi

    # 地面已在运行时跳过重复启动。
    if is_running "master${slot}"; then
        warn "Master${slot} 已运行，请勿重复启动"
        return 0
    fi

    # 清空旧日志，避免把上一次的连接记录误判为本次启动成功。
    : > "$log_file"

    # 切换到 DST 服务端目录，地面和洞穴都从这里启动。
    cd "$DST_ROOT/bin"

    # 在后台启动地面（Master），将输出写入当前槽位的日志。
    info "启动 Master${slot}..."
    screen -dmS "master${slot}" bash -c "$DST_BIN -console -cluster Cluster_${slot} -shard Master 2>&1 | sed --unbuffered 's/^/Master: /' > ${log_file}"

    # 等待地面预热 15 秒，期间每秒检查一次运行状态。
    info "等待 Master 预热(15s)..."
    for (( i = 1; i <= 15; i++ )); do
        if ! is_running "master${slot}"; then
            cat "$log_file" 2>/dev/null || true
            die "Master 在预热期间意外退出！请检查上述日志中的 Master 报错"
        fi
        sleep 1
    done

    # 启动洞穴（Caves），将日志追加到同一文件，用分片名区分来源。
    info "启动 Caves${slot}..."
    screen -dmS "caves${slot}" bash -c "$DST_BIN -console -cluster Cluster_${slot} -shard Caves 2>&1 | sed --unbuffered 's/^/Caves: /' >> ${log_file}"

    # 启动 3 秒后检查洞穴是否异常退出。
    info "正在验证 Caves 进程状态..."
    sleep 3
    if ! is_running "caves${slot}"; then
        cat "$log_file" 2>/dev/null || true
        die "Caves 进程在启动后瞬间崩溃！请检查上述日志中的 Caves 报错"
    fi

    # 通过日志确认分片连接成功后再报告启动完成。
    wait_for_startup "$log_file" "master${slot}"
}

# 向玩家广播停服倒计时，随后保存并关闭指定存档。
stop_server() {
    local slot="${1:-1}"

    # 两个分片都已停止时跳过关服流程。
    if ! is_running "master${slot}" && ! is_running "caves${slot}"; then
        warn "Cluster_${slot} 未运行"
        return 0
    fi

    info "正在停止 Cluster_${slot}..."

    # 通过地面向玩家广播停服公告和 5 秒倒计时。
    if is_running "master${slot}"; then
        screen -S "master${slot}" -X stuff $'c_announce("服务器将在5秒后关闭...")\n'
        sleep 1
        for i in 5 4 3 2 1; do
            screen -S "master${slot}" -X stuff "c_announce(\"${i}\")"$'\n'
            sleep 1
        done
    fi

    # 依次通知洞穴和地面保存进度并退出。
    screen -S "caves${slot}" -X stuff $'c_shutdown(true)\n' 2>/dev/null || true
    screen -S "master${slot}" -X stuff $'c_shutdown(true)\n' 2>/dev/null || true

    # 等待两个分片退出，超时后强制关闭仍在运行的会话。
    info "等待进程退出..."
    local retry=0
    while is_running "master${slot}" || is_running "caves${slot}"; do
        sleep 1
        (( ++retry ))
        if (( retry > 15 )); then
            warn "进程未响应，将强制停止"
            screen -S "caves${slot}" -X quit 2>/dev/null || true
            screen -S "master${slot}" -X quit 2>/dev/null || true
            break
        fi
    done

    info "Cluster_${slot} 已停止！"
}

# 检查并更新所有槽位共用的 DST 服务端。
update_server() {
    # 确保已安装解析远端版本信息所需的 jq。
    if ! command -v jq &>/dev/null; then
        warn "未检测到 jq，正在安装..."
        apt_get install -y jq || die "jq 安装失败，无法解析版本信息"
    fi

    info "正在检查 DST 服务端是否有新版本..."

    # 从本地 Steam 安装清单读取当前版本号。
    local manifest_file="$DST_ROOT/steamapps/appmanifest_343050.acf"
    local local_build_id="0"
    if [[ -f "$manifest_file" ]]; then
        local_build_id=$(grep -i '"buildid"' "$manifest_file" | grep -oP '"\K[0-9]+(?=")' | head -n 1 || true)
        local_build_id="${local_build_id:-0}"
    fi

    # 查询 Steam 公开分支的最新版本号。
    local remote_build_id=""

    remote_build_id=$(curl -s --connect-timeout 5 "https://api.steamcmd.net/v1/info/343050" | \
        jq -r '.data["343050"].depots.branches.public.buildid' 2>/dev/null || true)

    remote_build_id="${remote_build_id:-0}"

    # 远端版本查询失败时，确认所有槽位的地面均已停止后再强制更新。
    if ! [[ "$remote_build_id" =~ ^[0-9]+$ && "$remote_build_id" != "0" ]]; then
        if screen -list | grep -q "master"; then
            warn "获取最新版本信息失败，且检测到游戏正在运行。请先停止所有服务器再执行强制更新/校验"
            return 1
        fi

        warn "获取 Steam 最新版本信息失败，将执行强制更新..."
        update_dst_with_retry
        info "强制更新校验完成！"
        return 0
    fi

    # 版本一致时跳过更新。
    if [[ "$local_build_id" == "$remote_build_id" ]]; then
        info "当前已是最新版本 (Build ID: ${local_build_id})，无需更新"
    else
        # 只要还有一个槽位的地面在运行，就取消本次更新。
        if screen -list | grep -q "master"; then
            warn "发现新版本 (本地: ${local_build_id} -> 最新: ${remote_build_id})，请先停止所有运行中的服务器再执行更新"
            return 1
        fi

        info "开始下载更新..."
        update_dst_with_retry
        info "更新完成！"
    fi
}

# 删除指定槽位的存档及启动日志，保留其他槽位和游戏程序。
delete_server() {
    local slot="${1:-1}"
    local cluster_dir="$DST_KLEI_DIR/Cluster_${slot}"
    local log_file="$HOME/cluster${slot}.log"

    info "准备删除存档 Cluster_${slot} ..."

    # 任一分片仍在运行时先执行停服流程。
    if is_running "master${slot}" || is_running "caves${slot}"; then
        warn "检测到存档正在运行，将强制停止..."
        stop_server "$slot"
    fi

    # 删除存档目录及其中的配置、令牌和世界进度。
    if [[ -d "$cluster_dir" ]]; then
        rm -rf "$cluster_dir"
        info "已删除存档目录: $cluster_dir"
    else
        warn "存档目录不存在，无需删除"
    fi

    # 清理该槽位的启动日志。
    [[ -f "$log_file" ]] && rm -f "$log_file"

    info "存档 Cluster_${slot} 已删除！"
}

# 查询地面和洞穴的运行情况，向 Agent 返回存档状态。
check_status() {
    local slot="${1:-1}"
    local master_screen="master${slot}"
    local caves_screen="caves${slot}"
    
    # 分别检查两个分片，便于识别只有一个分片运行的情况。
    local master_up=0
    local caves_up=0

    if is_running "$master_screen"; then
        master_up=1
    fi

    if is_running "$caves_screen"; then
        caves_up=1
    fi

    # 以地面状态为准。地面运行时返回 RUNNING（0），否则返回 STOPPED（2）。
    if [[ $master_up -eq 1 ]] && [[ $caves_up -eq 1 ]]; then
        info "存档 Cluster_${slot} 状态: 地面 [运行中]，洞穴 [运行中]"
        echo "RUNNING"
        return 0
    
    elif [[ $master_up -eq 1 ]] && [[ $caves_up -eq 0 ]]; then
        warn "存档 Cluster_${slot} 状态: 地面 [运行中]，洞穴 [已停止]"
        echo "RUNNING"
        return 0
    
    elif [[ $master_up -eq 0 ]] && [[ $caves_up -eq 1 ]]; then
        warn "存档 Cluster_${slot} 状态: 地面 [已停止]，洞穴 [运行中]"
        echo "STOPPED"
        return 2
    
    else
        info "存档 Cluster_${slot} 状态: 地面 [已停止]，洞穴 [已停止]"
        echo "STOPPED"
        return 2
    fi
}

# 显示交互菜单并执行所选操作，存档管理默认使用槽位 1。
show_menu() {
    clear
    echo "================================="
    echo -e "${C_GREEN}     DST 饥荒服务器管理面板${C_RESET}"
    echo "================================="
    echo "  1. 初始化"
    echo "  2. 启动"
    echo "  3. 停止"
    echo "  4. 查看状态"
    echo "  5. 检查更新"
    echo "  6. 删除"
    echo "  7. 退出"
    echo "---------------------------------"
    read -rp "请选择[1-7]: " choice

    case "$choice" in
        1)
            # 重新初始化会清空槽位 1，已有存档时先向用户确认。
            if [[ -d "$DST_KLEI_DIR/Cluster_1" ]]; then
                read -rp "初始化会清空已有存档 Cluster_1，是否继续？[y/N] " confirm
                [[ "$confirm" =~ ^[Yy]$ ]] && init_cluster
            else
                init_cluster
            fi
            ;;
        2) start_server  ;;
        3) stop_server   ;;
        # 存档已停止时仍允许返回菜单继续操作。
        4) check_status || true ;;
        5) update_server ;;
        6) delete_server ;;
        7) exit 0 ;;
        *) warn "无效选项，请重新输入" ;;
    esac

    read -rp "按回车继续..."
}

# 检查部署环境和运行权限，按启动方式进入命令模式或交互模式。
main() {
    if [[ "$(whoami)" != "$CHARLES_USER" ]]; then

        # Agent 使用平台下发的脚本，跳过远端更新检查。
        [[ "${DST_NO_AUTO_UPDATE:-}" == "1" ]] || auto_update_script "$@"

        # 检查系统是否支持部署。
        check_os_version

        # 非 root 用户必须具备免密 sudo 权限，才能完成自动部署。
        if [[ "$(id -u)" -ne 0 ]]; then
            if ! command -v sudo &>/dev/null || ! sudo -n true &>/dev/null; then
                die "请配置 sudo 免密或使用 root 用户登录"
            fi
        fi

        # 准备游戏账号，切换身份后继续执行原命令。
        bootstrap_user "$@"
    fi

    # 命令模式下只执行指定操作，未指定槽位时默认使用槽位 1。
    if [[ $# -gt 0 ]]; then
        case "$1" in
            deploy) install_env ;;
            init)   init_cluster  "${2:-1}" "${3:-}" ;;
            start)  start_server  "${2:-1}" ;;
            stop)   stop_server   "${2:-1}" ;;
            status) check_status  "${2:-1}" ;;
            update) update_server ;;
            delete) delete_server "${2:-1}" ;;
            *)
                echo "用法: $0 [deploy|init|start|stop|status|update|delete] [1-5] [token]"
                exit 1
                ;;
        esac
    else
        # 交互模式下先部署游戏环境，再循环显示管理菜单。
        install_env
        while true; do
            show_menu
        done
    fi
}

main "$@"
