#!/bin/zsh
set -eu

source_dir="${0:A:h}"
sample_libraries="$source_dir/../ServerSample/Libraries"
login_item="$sample_libraries/getIcon Login Item.app"
build_dir=$(mktemp -d)
staged_binary=""
trap 'rm -rf -- "$build_dir"; [[ -z "$staged_binary" ]] || rm -f -- "$staged_binary"' EXIT
deployment_target=${MACOSX_DEPLOYMENT_TARGET:-26.0}

for architecture in arm64 x86_64; do
	swiftc -target "$architecture-apple-macos$deployment_target" \
		-module-cache-path "$build_dir/module-cache" \
		"$source_dir/getIcon.swift" -o "$build_dir/getIcon-$architecture"
done
lipo -create "$build_dir/getIcon-arm64" "$build_dir/getIcon-x86_64" -output "$build_dir/getIcon"
codesign --sign - "$build_dir/getIcon"
install_binary() {
	local destination=$1
	staged_binary=$(mktemp "${destination:h}/.getIcon.XXXXXX")
	cp -p "$build_dir/getIcon" "$staged_binary"
	mv -f "$staged_binary" "$destination"
	staged_binary=""
}

mkdir -p "$login_item/Contents/MacOS"
install_binary "$login_item/Contents/MacOS/getIcon"
codesign --force --sign - "$login_item"
install_binary "$source_dir/getIcon"
install_binary "$sample_libraries/getIcon"
