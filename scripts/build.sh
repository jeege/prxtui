#!/usr/bin/env bash
# 交叉编译 prxtui 到不同平台。
# 用法：
#   scripts/build.sh                          # 编译当前平台
#   scripts/build.sh -t linux/amd64           # 编译指定平台（可重复）
#   scripts/build.sh -t darwin/arm64 -t windows/amd64
#   scripts/build.sh --all                    # 编译全部支持的平台
#   scripts/build.sh --all -o dist --version 1.0.0
set -euo pipefail

# 默认使用本地 Go 工具链，避免自动下载 toolchain；可通过环境变量覆盖。
export GOTOOLCHAIN="${GOTOOLCHAIN:-local}"
export CGO_ENABLED=0

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# 支持的平台矩阵。
ALL_TARGETS=(
  linux/amd64
  linux/arm64
  linux/arm
  darwin/amd64
  darwin/arm64
  windows/amd64
  windows/arm64
)

TARGETS=()
OUT_DIR="dist"
VERSION="${VERSION:-}"
BUILD_ALL=0
LIST_ONLY=0
STRIP=1

usage() {
  cat <<'EOF'
用法: scripts/build.sh [选项]

选项:
  -t, --target OS/ARCH   指定编译目标，可多次指定，如 linux/amd64、darwin/arm64、windows/amd64
  -a, --all              编译全部支持的平台
  -o, --out DIR          输出目录（默认 dist）
      --version VERSION  注入版本号（覆盖 main.appVersion）
      --no-strip         不裁剪符号信息（默认 -s -w）
  -l, --list             列出支持的平台
  -h, --help             显示帮助

支持的平台:
  linux/amd64  linux/arm64  linux/arm
  darwin/amd64 darwin/arm64
  windows/amd64 windows/arm64

示例:
  scripts/build.sh
  scripts/build.sh -t linux/amd64 -t darwin/arm64
  scripts/build.sh --all
EOF
}

need_value() {
  if [[ $# -lt 2 || -z "${2:-}" ]]; then
    echo "错误: 选项 $1 需要一个参数" >&2
    exit 1
  fi
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -t|--target)
      need_value "$@"
      TARGETS+=("$2")
      shift 2
      ;;
    -a|--all)
      BUILD_ALL=1
      shift
      ;;
    -o|--out)
      need_value "$@"
      OUT_DIR="$2"
      shift 2
      ;;
    --version)
      need_value "$@"
      VERSION="$2"
      shift 2
      ;;
    --no-strip)
      STRIP=0
      shift
      ;;
    -l|--list)
      LIST_ONLY=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "错误: 未知选项 $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ "$LIST_ONLY" -eq 1 ]]; then
  printf '%s\n' "${ALL_TARGETS[@]}"
  exit 0
fi

is_supported() {
  local target="$1"
  local t
  for t in "${ALL_TARGETS[@]}"; do
    if [[ "$t" == "$target" ]]; then
      return 0
    fi
  done
  return 1
}

if [[ "$BUILD_ALL" -eq 1 ]]; then
  TARGETS+=("${ALL_TARGETS[@]}")
fi

if [[ ${#TARGETS[@]} -eq 0 ]]; then
  host_os="$(go env GOHOSTOS)"
  host_arch="$(go env GOHOSTARCH)"
  TARGETS=("${host_os}/${host_arch}")
fi

# 校验目标列表并去重。
declare -a UNIQUE_TARGETS=()
for target in "${TARGETS[@]}"; do
  if ! is_supported "$target"; then
    echo "错误: 不支持的平台 $target" >&2
    echo "可用平台: ${ALL_TARGETS[*]}" >&2
    exit 1
  fi
  duplicate=0
  # 兼容 bash 3.2（macOS 自带）：空数组在 set -u 下展开会报错。
  for seen in ${UNIQUE_TARGETS[@]+"${UNIQUE_TARGETS[@]}"}; do
    if [[ "$seen" == "$target" ]]; then
      duplicate=1
      break
    fi
  done
  if [[ "$duplicate" -eq 0 ]]; then
    UNIQUE_TARGETS+=("$target")
  fi
done
TARGETS=("${UNIQUE_TARGETS[@]}")

ldflags=""
if [[ "$STRIP" -eq 1 ]]; then
  ldflags="-s -w"
fi
if [[ -n "$VERSION" ]]; then
  ldflags="${ldflags:+$ldflags }-X main.appVersion=${VERSION}"
fi

mkdir -p "$OUT_DIR"
echo "输出目录: $OUT_DIR"
[[ -n "$VERSION" ]] && echo "版本号: $VERSION"

for target in "${TARGETS[@]}"; do
  goos="${target%%/*}"
  goarch="${target##*/}"
  ext=""
  if [[ "$goos" == "windows" ]]; then
    ext=".exe"
  fi
  out_file="$OUT_DIR/${goos}-${goarch}/prxtui${ext}"
  mkdir -p "$(dirname "$out_file")"
  echo "==> 编译 $target -> $out_file"
  args=(-trimpath -o "$out_file")
  if [[ -n "$ldflags" ]]; then
    args+=(-ldflags "$ldflags")
  fi
  GOOS="$goos" GOARCH="$goarch" go build "${args[@]}" .
done

echo "完成: ${#TARGETS[@]} 个目标"
