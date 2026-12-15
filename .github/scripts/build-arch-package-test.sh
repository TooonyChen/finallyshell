#!/usr/bin/env bash
# Run inside the build container. Check the package that will be published,
# not makepkg's staging directory, without executing any target code.
set -euo pipefail
export LC_ALL=C
arch=$1
version=$2
case $arch in
  x86_64) machine='Advanced Micro Devices X86-64' ;;
  aarch64) machine='AArch64' ;;
  *) echo "Unexpected architecture: $arch" >&2; exit 1 ;;
esac

fail() { echo "Invalid Arch Linux package: $*" >&2; exit 1; }

# MyGo drops the hyphen before preview.N so pacman orders previews below
# the corresponding stable version, not above it as with .preview.N.
pkgver=${version/-preview./preview.}
if [[ $version == *-preview.* ]]; then
  [[ $(vercmp "$pkgver" "${version%-preview.*}") == -1 ]] || fail "version $pkgver"
fi
files=(*.pkg.tar.zst)
[[ ${#files[@]} == 1 && ${files[0]} == "finallyshell-$pkgver-1-$arch.pkg.tar.zst" ]] || fail "files: ${files[*]}"
mkdir check
bsdtar -xf "${files[0]}" -C check
cd check
for field in 'pkgname = finallyshell' "pkgver = $pkgver-1" "arch = $arch" \
  'optdepend = libsecret: Store credentials through Secret Service' \
  'optdepend = libayatana-appindicator: System tray support'; do
  grep -Fxq "$field" .PKGINFO || fail "missing $field"
done
[[ $(grep '^depend = ' .PKGINFO) == 'depend = gtk3' ]] || fail 'unexpected runtime dependencies'

app=opt/finallyshell
[[ -L usr/bin/finallyshell && usr/bin/finallyshell -ef $app/finallyshell && -x usr/bin/finallyshell ]] || fail 'launcher'
for file in "$app/finallyshell" "$app/libghostty-vt.so"; do
  readelf -h "$file" | grep -E "Machine: +$machine$" >/dev/null || fail "wrong architecture: $file"
done
for file in usr/share/applications/finallyshell.desktop usr/share/icons/hicolor/{256x256,512x512}/apps/finallyshell.png; do
  [[ -s $file ]] || fail "missing $file"
done
for file in LICENSE THIRD_PARTY_LICENSES; do
  cmp "$app/$file.txt" "usr/share/licenses/finallyshell/$file" || fail "$file"
done
echo "Verified ${files[0]}"
