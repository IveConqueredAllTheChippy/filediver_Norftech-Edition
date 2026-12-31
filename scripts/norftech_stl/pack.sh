#!/bin/sh
# Packs the Blender add-on with its program for Windows and Linux: pack.sh <output.zip>
set -e
here=$(cd "$(dirname "$0")" && pwd)
out=$(realpath -m "$1")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/norftech_stl/bin"
cp "$here/__init__.py" "$here/blender_manifest.toml" "$tmp/norftech_stl/"
cp "$here/../../LICENSES/GPL-3.0-or-later.txt" "$tmp/norftech_stl/LICENSE.txt"
cd "$here/../.."
export CGO_ENABLED=0 GOARCH=amd64
GOOS=windows go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$tmp/norftech_stl/bin/norftech-stl.exe" ./cmd/norftech-stl
GOOS=linux go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$tmp/norftech_stl/bin/norftech-stl" ./cmd/norftech-stl
cd "$tmp"
rm -f "$out"
python3 -c "import shutil,sys; shutil.make_archive(sys.argv[1][:-4], 'zip', '.', 'norftech_stl')" "$out"
