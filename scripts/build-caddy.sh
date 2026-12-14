#!/bin/sh
# Build the two archives consumed by core/domains without adding Caddy's
# dependencies to Berth's Go module. Requires Go and Python 3.
set -eu
version=2.11.9
plugin=v0.1.1-0.20260612195517-5625512f24f6
dest=$(cd "$(dirname "$0")/../core/domains/bundle" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
export GOWORK=off CGO_ENABLED=0 GOOS=linux
go mod init berth.local/caddy
go mod edit -require="github.com/caddyserver/caddy/v2@v$version" -require="github.com/mholt/caddy-ratelimit@$plugin"
cat > main.go <<'GO'
package main

import (
	_ "time/tzdata"

	caddycmd "github.com/caddyserver/caddy/v2/cmd"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
	_ "github.com/mholt/caddy-ratelimit"
)

func main() { caddycmd.Main() }
GO
go mod download github.com/caddyserver/caddy/v2 github.com/mholt/caddy-ratelimit
src=$(go list -m -f '{{.Dir}}' github.com/caddyserver/caddy/v2)
mod=$(go list -m -f '{{.Dir}}' github.com/mholt/caddy-ratelimit)
cp "$src/LICENSE" "$src/README.md" .
cp "$mod/LICENSE" LICENSE.caddy-ratelimit
printf 'Berth custom Caddy v%s with github.com/mholt/caddy-ratelimit %s\n' "$version" "$plugin" > BUILD.txt
for arch in arm64 amd64; do
    GOARCH=$arch go build -mod=mod -trimpath -buildvcs=false -ldflags="-s -w" -o caddy .
    go version -m caddy | grep -F "github.com/mholt/caddy-ratelimit"
    file="caddy_${version}_ratelimit_linux_${arch}.tar.gz"
    python3 - "$file" <<'PY'
import gzip, hashlib, sys, tarfile
with open(sys.argv[1], "wb") as out, gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0, compresslevel=6) as gz:
    with tarfile.open(fileobj=gz, mode="w|", format=tarfile.USTAR_FORMAT) as tar:
        for name in ["LICENSE", "LICENSE.caddy-ratelimit", "README.md", "BUILD.txt", "caddy"]:
            info = tar.gettarinfo(name)
            info.mtime = info.uid = info.gid = 0
            info.uname = info.gname = ""
            info.mode = 0o755 if name == "caddy" else 0o644
            with open(name, "rb") as f:
                tar.addfile(info, f)
with open(sys.argv[1], "rb") as f:
    print(sys.argv[1], hashlib.sha256(f.read()).hexdigest())
PY
done
go mod verify
mv ./*.tar.gz "$dest/"
