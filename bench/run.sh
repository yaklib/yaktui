#!/bin/sh
# Builds the benchmark apps and measures them, which takes about a minute.
# macOS only. Needs cargo and rustc for ratatui, which is skipped without.
set -e
cd "$(dirname "$0")"
export CC=/usr/bin/clang SDKROOT="$(/usr/bin/xcrun --show-sdk-path)"
export CARGO_TARGET_AARCH64_APPLE_DARWIN_LINKER="$CC"
mkdir -p bin
go build -o bin/ ./measure ./yaktui ./bubbletea ./zerotui
apps="bin/yaktui bin/bubbletea bin/zerotui"
if command -v rustc >/dev/null; then
	(cd ratatui && cargo build --release)
	cp ratatui/target/release/bench-ratatui bin/ratatui
	apps="$apps bin/ratatui"
fi
exec ./bin/measure "$@" $apps
