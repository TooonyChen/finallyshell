#!/usr/bin/env bash
# Package an existing MyGo Linux build, without changing its archive or PKGBUILD.
#   .github/scripts/build-arch-package.sh linux/amd64 0.6.1-preview.7
set -euo pipefail

case ${1:-} in
  linux/amd64) arch=x86_64 ;;
  linux/arm64) arch=aarch64 ;;
  *) echo "usage: $0 linux/{amd64,arm64} version" >&2; exit 2 ;;
esac
version=${2:?missing version}
target=${1/\//-}
dir=dist/$target
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Only pass the inputs of makepkg to the container. The two architectures
# have different archives and checksums, but the icons have the same names.
cp "$dir/finallyshell-$version-$target.tar.gz" "$dir"/finallyshell-{256x256,512x512}.png "$work/"
cp "$(dirname "$0")/build-arch-package-test.sh" "$work/"

# Check the MyGo template before adapting it. In particular, don't silently
# discard new dependencies or let the host strip a cross-built executable.
for line in "pkgname='finallyshell'" "arch=('$arch')" "pkgdesc='Finallyshell'" \
  "license=('LicenseRef-custom')" "depends=('gtk3' 'webkit2gtk-4.1')" \
  "options=('!strip' '!debug')" 'package() {'; do
  if [[ $(grep -Fxc "$line" "$dir/PKGBUILD") != 1 ]]; then
    echo "Unexpected MyGo PKGBUILD: expected one occurrence of $line" >&2
    exit 1
  fi
done

# Keep MyGo's version, checksums and entire install function. Changing
# linux.webview or linux.command in mygo.json would also change other formats.
sed -E '/^(pkgdesc|license|depends)=/d; s/^package\(\) \{$/_mygo_package() {/' \
  "$dir/PKGBUILD" > "$work/PKGBUILD"
cat >> "$work/PKGBUILD" <<'EOF'

pkgdesc='Native SSH client with SFTP and server monitoring'
license=('PolyForm-Noncommercial-1.0.0 OR LicenseRef-PolyForm-Internal-Use-1.0.0')
depends=('gtk3')
optdepends=('libsecret: Store credentials through Secret Service'
            'libayatana-appindicator: System tray support')

package() {
  _mygo_package
  install -d "$pkgdir/usr/bin"
  ln -s ../../opt/finallyshell/finallyshell "$pkgdir/usr/bin/finallyshell"
  local file
  for file in LICENSE THIRD_PARTY_LICENSES; do
    install -Dm644 "$pkgdir/opt/finallyshell/$file.txt" "$pkgdir/usr/share/licenses/finallyshell/$file"
  done
}
EOF

# No target code runs here. The container needs neither network access nor
# the target's runtime dependencies. makepkg still checks every source hash.
image=archlinux:base-devel@sha256:77c25013573c376b92eb96021aa0e2920d7430c0cb81c44dcfe98838d4b05b4a
docker run --rm --network none --user "$(id -u):$(id -g)" \
  -e HOME=/tmp -e CARCH="$arch" -v "$work:/build" -w /build \
  "$image" bash -ec '
    makepkg --nodeps --nosign --noconfirm
    bash build-arch-package-test.sh "$CARCH" "$1"
  ' bash "$version"
cp "$work"/*.pkg.tar.zst "$dir/"
