#!/bin/bash
set -euo pipefail

# 実行時のカレントディレクトリに依存せず、macOS用Universal Binaryを作成します。
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
output_dir="$script_dir/../ServerSample"
output="$output_dir/FolderWebSarver"

for command in go lipo; do
    if ! command -v "$command" >/dev/null 2>&1; then
        echo "必要なコマンドが見つかりません: $command" >&2
        exit 1
    fi
done

mkdir -p "$output_dir"
build_dir="$(mktemp -d "$output_dir/.FolderWebSarver-build.XXXXXX")"
trap 'rm -rf -- "$build_dir"' EXIT

cd "$script_dir"
for arch in amd64 arm64; do
    echo "macOS ($arch) 用にビルドしています..."
    GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 go build \
        -o "$build_dir/FolderWebSarver-$arch" ./cmd/server
done

lipo -create \
    "$build_dir/FolderWebSarver-amd64" \
    "$build_dir/FolderWebSarver-arm64" \
    -output "$build_dir/FolderWebSarver"
lipo "$build_dir/FolderWebSarver" -verify_arch x86_64
lipo "$build_dir/FolderWebSarver" -verify_arch arm64
chmod 755 "$build_dir/FolderWebSarver"
# 両アーキテクチャのビルドと検証が成功してから既存の実行ファイルを置換します。
mv -f "$build_dir/FolderWebSarver" "$output"
echo "更新しました: $output"
