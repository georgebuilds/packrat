#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob

dist=$(cd "${1:-dist}" && pwd)
compiler=$(go env GOVERSION)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

(cd "$dist" && sha256sum --strict --check checksums.txt)

for target in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64 windows_amd64; do
    ext=tar.gz
    binary=packrat
    if [[ $target == windows_* ]]; then
        ext=zip
        binary=packrat.exe
    fi
    archives=("$dist"/packrat_*_"$target"."$ext")
    if (( ${#archives[@]} != 1 )); then
        printf 'Expected one %s archive in %s\n' "$target" "$dist" >&2
        exit 1
    fi

    destination="$work/$target"
    mkdir "$destination"
    if [[ $ext == zip ]]; then
        unzip -q "${archives[0]}" -d "$destination"
    else
        tar -xzf "${archives[0]}" -C "$destination"
        test -x "$destination/$binary"
    fi
    test -s "$destination/$binary"
    for file in README.md LICENSE plugins/*.sh; do
        cmp "$file" "$destination/$file"
    done
    go version -m "$destination/$binary" > "$destination/build-info"
    grep -Fxq $'\tbuild\tGOOS='"${target%_*}" "$destination/build-info"
    grep -Fxq $'\tbuild\tGOARCH='"${target#*_}" "$destination/build-info"
    grep -Fxq $'\tbuild\tCGO_ENABLED=0' "$destination/build-info"
    grep -Fxq "$destination/$binary: $compiler" "$destination/build-info"

    name=${archives[0]##*/}
    version=${name#packrat_}
    version=${version%_"$target"."$ext"}
    if [[ $target == linux_amd64 ]]; then
        output=$("$destination/$binary" --version)
        [[ $output == "packrat $version (commit: "*", built: "*")" ]]
        python3 scripts/smoke-tui.py "$destination/$binary"
    fi
done

for arch in amd64 arm64; do
    debs=("$dist"/packrat_*_linux_"$arch".deb)
    rpms=("$dist"/packrat_*_linux_"$arch".rpm)
    if (( ${#debs[@]} != 1 || ${#rpms[@]} != 1 )); then
        printf 'Expected one deb and one rpm for linux/%s in %s\n' "$arch" "$dist" >&2
        exit 1
    fi
    test -s "${rpms[0]}"
    destination="$work/deb-$arch"
    dpkg-deb -x "${debs[0]}" "$destination"
    cmp "$work/linux_$arch/packrat" "$destination/usr/bin/packrat"
    for file in plugins/*.sh; do
        plugin="$destination/usr/share/packrat/$file"
        cmp "$file" "$plugin"
        test -x "$plugin"
    done
done
