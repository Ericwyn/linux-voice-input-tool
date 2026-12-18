#!/usr/bin/env bash
# make deb supplies a fresh bundle. Direct invocation builds it first.
set -euo pipefail
umask 022
cd "$(dirname "$0")/.."
if (( $# == 0 )); then
	exec make deb
fi
if ! command -v dpkg-deb >/dev/null; then
	echo '需要 dpkg-deb，请先安装 dpkg。' >&2
	exit 1
fi
if [[ $(go env GOOS)/$(go env GOARCH) != linux/amd64 ]]; then
	echo '当前仅提供 Linux amd64 的 sherpa-onnx 运行库。' >&2
	exit 1
fi

name=linux-voice-input
bundle=$(realpath "$1")
out=$(dirname "$bundle")
version=$(sed -n 's/^const Version = "\([^"]*\)"$/\1/p' version/version.go)
: "${version:?无法读取 version/version.go 的版本号}"
version=${DEB_VERSION:-$version-1}
dpkg --validate-version "$version"

# Only install.sh knows the installed layout. No maintainer scripts are
# needed: the package owns its files and never mutates a user's HOME.
work=$(mktemp -d "$out/.deb.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
root="$work/root"
DESTDIR="$root" "$bundle/install.sh" --prefix /usr
install -d -m 0755 "$root/DEBIAN"
size=$(du -sk "$root/usr" | cut -f1)
cat > "$root/DEBIAN/control" <<EOF
Package: $name
Version: $version
Architecture: amd64
Section: utils
Priority: optional
Maintainer: Ericwyn <Ericwyn@users.noreply.github.com>
Homepage: https://github.com/Ericwyn/linux-voice-input-tool
Installed-Size: $size
Depends: libc6 (>= 2.34), libgcc-s1, libstdc++6, libportaudio2, libgtk-4-1 (>= 4.14), hicolor-icon-theme, xdg-utils
Recommends: xdotool, xdg-desktop-portal
Suggests: xdg-desktop-portal-gnome, gnome-shell-extension-appindicator
Description: Offline voice input with a system tray and native settings
 Dictate into the active window on X11 or GNOME Wayland. Uses SenseVoice
 and optional Qwen3-ASR on the local CPU. Models are installed separately.
EOF
(cd "$root" && find usr -type f -print0 | LC_ALL=C sort -z | xargs -0 md5sum >DEBIAN/md5sums)
file="${name}_${version}_amd64.deb"
dpkg-deb --root-owner-group -Zxz -z3 --build "$root" "$work/$file"
mv -f "$work/$file" "$out/$file"
echo "已生成：$out/$file"
