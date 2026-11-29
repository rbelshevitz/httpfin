#!/usr/bin/env sh

set -eu

# Build release-ready dynamic modules from the same Dockerfile used by the
# demo image. The module is intentionally extracted from the matching NGINX
# image instead of being copied between libc or architecture environments.

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
OUT_DIR=${OUT_DIR:-"$ROOT/dist/nginx-modules"}
IMAGE_PREFIX=${IMAGE_PREFIX:-httpfin-nginx-module}
NGINX_VERSIONS=${NGINX_VERSIONS:-"1.28.3 1.30.8 1.31.10"}
PLATFORM=${PLATFORM:-}

mkdir -p "$OUT_DIR"

for version in $NGINX_VERSIONS; do
    image="${IMAGE_PREFIX}:${version}"
    build_args="--build-arg NGINX_VERSION=${version}"
    if [ -n "$PLATFORM" ]; then
        build_args="$build_args --platform $PLATFORM"
    fi

    echo "==> building NGINX ${version}"
    # shellcheck disable=SC2086
    docker build $build_args -t "$image" "$ROOT"

    arch=$(docker image inspect --format '{{.Architecture}}' "$image")
    target="$OUT_DIR/nginx-${version}/linux-${arch}"
    mkdir -p "$target"

    container=$(docker create --entrypoint /bin/true "$image")
    trap 'docker rm -f "$container" >/dev/null 2>&1 || true' EXIT HUP INT TERM
    docker cp "$container:/usr/lib/nginx/modules/ngx_http_httpfin_module.so" \
        "$target/ngx_http_httpfin_module.so"
    docker rm "$container" >/dev/null
    trap - EXIT HUP INT TERM

    cp "$ROOT/LICENSE" "$target/httpfin-LICENSE"
    cp "$ROOT/THIRD_PARTY_NOTICES.md" "$target/THIRD_PARTY_NOTICES.md"
    docker run --rm --entrypoint nginx "$image" -V 2>"$target/nginx-V.txt" || true
    sha256sum "$target/ngx_http_httpfin_module.so" >"$target/SHA256SUMS"
    printf '%s\n' \
        "module=ngx_http_httpfin_module.so" \
        "nginx_version=${version}" \
        "architecture=${arch}" \
        "image=${image}" \
        "source=Dockerfile" \
        "compat=--with-compat" \
        >"$target/BUILD.txt"
done

find "$OUT_DIR" -type f -name 'ngx_http_httpfin_module.so' -print
