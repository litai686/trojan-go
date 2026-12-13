#!/usr/bin/env bash
#
# 只编译 trojan-go 二进制，不打包桌面客户端、不生成 zip。
#
# 用法:
#   ./build.sh                          # 当前平台
#   ./build.sh --all                    # 常用平台交叉编译
#   ./build.sh --target linux-arm64     # 指定平台，逗号分隔
#   ./build.sh --tags mini              # 构建标签，默认 full
#   ./build.sh --clean                  # 清理 build/
#   ./build.sh --install /usr/local/bin # 编译并安装本机产物
#
set -euo pipefail

NAME="trojan-go"
BUILD_DIR="build"
GO="${GO:-go}"
TAGS="${TAGS:-full}"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
CYAN='\033[0;36m'
NC='\033[0m'

log()  { printf '%b[*]%b %s\n' "$GREEN" "$NC" "$*"; }
info() { printf '%b    %b %s\n' "$CYAN" "$NC" "$*"; }
warn() { printf '%b[!]%b %s\n' "$YELLOW" "$NC" "$*" >&2; }
die()  { printf '%b[x]%b %s\n' "$RED" "$NC" "$*" >&2; exit 1; }

usage() {
	cat <<'EOF'
trojan-go 编译脚本（只生成 trojan-go 二进制）

用法:
  ./build.sh [选项]

选项:
  --all                   交叉编译常用平台:
                          linux-amd64, linux-arm64, linux-armv7,
                          darwin-amd64, darwin-arm64,
                          windows-amd64, windows-arm64
  --target <平台列表>     指定平台, 逗号分隔, 例如 linux-amd64,darwin-arm64
  --tags <标签>           构建标签, 默认 full
  --clean                 清理 build 目录后退出
  --install [目录]        编译本机平台并安装, 默认 /usr/local/bin
  -h, --help              显示帮助

环境变量:
  GO                      指定 go 可执行文件, 默认 go
  TAGS                    默认构建标签, 默认 full

产物:
  build/<os>-<arch>/trojan-go 或 trojan-go.exe

示例:
  ./build.sh
  ./build.sh --all
  ./build.sh --target linux-amd64,windows-amd64
  ./build.sh --tags full --clean
EOF
}

check_go() {
	command -v "$GO" >/dev/null 2>&1 || die "未找到 go 命令, 请先安装 Go: https://go.dev/dl/"
	log "使用 $("$GO" version) ($("$GO" env GOOS)/$("$GO" env GOARCH))"
}

normalize_arch() {
	case "$1" in
		x86_64|amd64) echo "amd64" ;;
		aarch64|arm64) echo "arm64" ;;
		armv7l|armv7) echo "armv7" ;;
		armv6l|armv6) echo "armv6" ;;
		armv5l|armv5) echo "armv5" ;;
		i386|i486|i586|i686|386) echo "386" ;;
		*) echo "$1" ;;
	esac
}

host_target() {
	local os arch
	if command -v uname >/dev/null 2>&1; then
		os=$(uname -s | tr '[:upper:]' '[:lower:]')
		case "$os" in
			linux*) os="linux" ;;
			darwin*) os="darwin" ;;
			mingw*|msys*|cygwin*) os="windows" ;;
			*) die "不支持的操作系统: $os" ;;
		esac
		arch=$(normalize_arch "$(uname -m)")
	else
		os=$("$GO" env GOOS)
		arch=$("$GO" env GOARCH)
	fi
	echo "${os}-${arch}"
}

# parse_target <os-arch[variant]> -> os|goarch|goarm|gomips|target
parse_target() {
	local raw="$1" os rest arch goarm gomips target
	os="${raw%%-*}"
	rest="${raw#*-}"
	[ "$os" != "$raw" ] || die "平台格式应为 os-arch: $raw"

	arch="$rest"
	goarm=""
	gomips=""
	target="$raw"

	case "$rest" in
		armv5|armv6|armv7)
			arch="arm"
			goarm="${rest#armv}"
			;;
		arm)
			arch="arm"
			;;
		mips-softfloat|mips-hardfloat)
			arch="mips"
			gomips="${rest#mips-}"
			;;
		mipsle-softfloat|mipsle-hardfloat)
			arch="mipsle"
			gomips="${rest#mipsle-}"
			;;
		mips|mipsle|mips64|mips64le|amd64|arm64|386)
			;;
		*)
			die "不支持的架构: $rest"
			;;
	esac

	case "$os" in
		linux|darwin|windows|freebsd) ;;
		*) die "不支持的系统: $os" ;;
	esac

	printf '%s|%s|%s|%s|%s\n' "$os" "$arch" "$goarm" "$gomips" "$target"
}

build_one() {
	local goos="$1" goarch="$2" goarm="$3" gomips="$4" target="$5"
	local ext="" out_dir out
	if [ "$goos" = "windows" ]; then
		ext=".exe"
	fi
	out_dir="${BUILD_DIR}/${target}"
	out="${out_dir}/${NAME}${ext}"
	mkdir -p "$out_dir"

	log "编译 ${target} (GOOS=${goos} GOARCH=${goarch}${goarm:+ GOARM=${goarm}}${gomips:+ GOMIPS=${gomips}})"
	(
		export CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch"
		if [ -n "$goarm" ]; then export GOARM="$goarm"; fi
		if [ -n "$gomips" ]; then export GOMIPS="$gomips"; fi
		"$GO" build -tags "$TAGS" -trimpath -ldflags "-s -w -buildid=" -o "$out" .
	)
	[ -f "$out" ] || die "编译失败: ${target}"
	local size
	size=$(wc -c <"$out" | tr -d ' ')
	info "-> ${out} (${size} bytes)"
}

TARGETS=""
CLEAN=0
INSTALL_DIR=""

while [ $# -gt 0 ]; do
	case "$1" in
		--all)
			TARGETS="linux-amd64,linux-arm64,linux-armv7,darwin-amd64,darwin-arm64,windows-amd64,windows-arm64"
			shift
			;;
		--target)
			[ $# -ge 2 ] || die "--target 需要指定平台"
			TARGETS="$2"
			shift 2
			;;
		--target=*) TARGETS="${1#*=}"; shift ;;
		--tags)
			[ $# -ge 2 ] || die "--tags 需要指定标签"
			TAGS="$2"
			shift 2
			;;
		--tags=*) TAGS="${1#*=}"; shift ;;
		--clean)
			CLEAN=1
			shift
			;;
		--install)
			if [ $# -ge 2 ] && [ "${2#-}" = "$2" ]; then
				INSTALL_DIR="$2"
				shift 2
			else
				INSTALL_DIR="/usr/local/bin"
				shift
			fi
			;;
		--install=*) INSTALL_DIR="${1#*=}"; shift ;;
		-h|--help)
			usage
			exit 0
			;;
		*)
			die "未知参数: $1 (使用 --help 查看帮助)"
			;;
	esac
done

cd "$(dirname "$0")"

if [ "$CLEAN" -eq 1 ]; then
	log "清理 ${BUILD_DIR}/ ..."
	rm -rf "$BUILD_DIR"
	log "清理完成"
	exit 0
fi

check_go
log "构建标签: ${TAGS}"

HOST_TARGET=$(host_target)
if [ -z "$TARGETS" ]; then
	TARGETS="$HOST_TARGET"
fi

old_ifs="$IFS"
IFS=','
for target in $TARGETS; do
	IFS="$old_ifs"
	target=$(echo "$target" | tr -d ' ')
	[ -n "$target" ] || continue
	parsed=$(parse_target "$target")
	t_os="${parsed%%|*}"
	rest="${parsed#*|}"
	t_arch="${rest%%|*}"
	rest="${rest#*|}"
	t_arm="${rest%%|*}"
	rest="${rest#*|}"
	t_mips="${rest%%|*}"
	rest="${rest#*|}"
	t_target="${rest%%|*}"
	build_one "$t_os" "$t_arch" "$t_arm" "$t_mips" "$t_target"
	IFS=','
done
IFS="$old_ifs"

if [ -n "$INSTALL_DIR" ]; then
	host="$HOST_TARGET"
	os="${host%%-*}"
	ext=""
	if [ "$os" = "windows" ]; then
		ext=".exe"
	fi
	bin="${BUILD_DIR}/${host}/${NAME}${ext}"
	[ -f "$bin" ] || die "未找到本机产物 ${bin}，请先编译本机平台"
	mkdir -p "$INSTALL_DIR"
	log "安装到 ${INSTALL_DIR}/${NAME}${ext}"
	if command -v install >/dev/null 2>&1; then
		install -m 0755 "$bin" "${INSTALL_DIR}/${NAME}${ext}"
	else
		cp -f "$bin" "${INSTALL_DIR}/${NAME}${ext}"
	fi
	info "安装完成"
fi

log "编译完成，产物位于 ${BUILD_DIR}/"
