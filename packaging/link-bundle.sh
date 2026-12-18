#!/usr/bin/env bash
# sherpa's #cgo LDFLAGS includes an absolute module-cache rpath. Keep its
# link-time -L flags, but ship only the $ORIGIN/lib search path from make.
set -eu
args=()
for arg; do
	case "$arg" in
		-Wl,-rpath,/*/sherpa-onnx-go-linux@*/lib/*) continue ;;
	esac
	args+=("$arg")
done
exec "${CC:-cc}" "${args[@]}"
