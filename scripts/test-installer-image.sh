#!/usr/bin/env bash
# Several variables are read only by installer functions sourced at run time.
# shellcheck disable=SC2034
set -Eeuo pipefail

# Checks how the installer chooses the image it runs: the one already on the
# host, the one published for the exact commit, or one built on the host. The
# container engines are stubs that keep their images in a directory, so this
# needs no root, network, or container engine.

readonly INSTALLER=deploy/install.sh
readonly COMMIT=1111111111111111111111111111111111111111
readonly OTHER_COMMIT=2222222222222222222222222222222222222222
TEMP_DIR=$(mktemp -d)
readonly TEMP_DIR
trap 'rm -rf "$TEMP_DIR"' EXIT

fail() {
    printf 'installer image test failed: %s\n' "$*" >&2
    exit 1
}

# --- Stubs ------------------------------------------------------------------

# An image is a file named after its name (with / and : replaced) that holds
# "<id> <revision> <os/arch>". REGISTRY holds what a pull can find.
export IMAGES="$TEMP_DIR/images" REGISTRY="$TEMP_DIR/registry" ENGINE_LOG="$TEMP_DIR/engine.log"
mkdir -p "$TEMP_DIR/bin"
cat > "$TEMP_DIR/bin/docker" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$ENGINE_LOG"
file_of() { printf '%s' "${1//[\/:]/_}"; }
case "$1 ${2:-}" in
    'image inspect')
        format=$4 name=$5
        if [[ -f "$IMAGES/$(file_of "$name")" ]]; then
            read -r id revision platform < "$IMAGES/$(file_of "$name")"
        elif line=$(grep -hs "^$name " "$IMAGES"/* "$IMAGES/.untagged" | head -n1) && [[ -n "$line" ]]; then
            read -r id revision platform <<<"$line"
        else
            exit 1
        fi
        case "$format" in
            '{{.Id}}') printf '%s\n' "$id" ;;
            '{{len .RepoTags}}') cat "$IMAGES"/* 2>/dev/null | grep -c "^$id " || true ;;
            *) printf '%s %s\n' "$revision" "$platform" ;;
        esac
        ;;
    'image rm')
        rm -f "$IMAGES/$(file_of "$3")"
        ;;
    'pull '*)
        if [[ -f "$REGISTRY/after" ]]; then
            left=$(<"$REGISTRY/after")
            if ((left > 0)); then printf '%s' "$((left - 1))" > "$REGISTRY/after"; exit 1; fi
        fi
        cp "$REGISTRY/$(file_of "$2")" "$IMAGES/" 2>/dev/null || { echo 'manifest unknown' >&2; exit 1; }
        ;;
    'tag '*)
        [[ ! -f "$IMAGES/$(file_of "$3")" ]] || cat "$IMAGES/$(file_of "$3")" >> "$IMAGES/.untagged"
        cp "$IMAGES/$(file_of "$2")" "$IMAGES/$(file_of "$3")"
        ;;
    'compose '*)
        [[ "$*" == *' build' ]] || exit 0
        printf 'built with revision %s\n' "${SLOWMEET_VCS_REF:-none}" >> "$ENGINE_LOG"
        exit "${FAKE_BUILD_STATUS:-0}"
        ;;
esac
STUB
cp "$TEMP_DIR/bin/docker" "$TEMP_DIR/bin/podman"
cat > "$TEMP_DIR/bin/podman-compose" <<'STUB'
#!/usr/bin/env bash
exec docker compose "$@"
STUB
# shellcheck disable=SC2016
printf '#!/usr/bin/env bash\nprintf "%%s\\n" "${FAKE_MACHINE:-x86_64}"\n' > "$TEMP_DIR/bin/uname"
printf '#!/usr/bin/env bash\necho %s\n' "$COMMIT" > "$TEMP_DIR/bin/git"
printf '#!/usr/bin/env bash\nexit 0\n' > "$TEMP_DIR/bin/sleep"
chmod +x "$TEMP_DIR/bin/"*
export PATH="$TEMP_DIR/bin:$PATH"

# --- Installer functions under test ------------------------------------------

INSTALL_DIR="$TEMP_DIR/slowmeet"
container_engine=docker
log() { printf '%s\n' "$*"; }
# shellcheck source=/dev/null
source <(sed -n '/^compose_file_is_configured() {/,/^docker_lxc_error_in_output() {/p' "$INSTALLER" | sed '$d')
for required in prepare_image fetch_prebuilt_image image_matches_commit compose_files_are_stock remove_replaced_image; do
    declare -F "$required" >/dev/null || fail "the installer no longer defines $required"
done
published=$PREBUILT_IMAGE:sha-$COMMIT

file_of() { printf '%s' "${1//[\/:]/_}"; }
reset_host() {
    rm -rf "$IMAGES" "$REGISTRY" "$INSTALL_DIR"
    mkdir -p "$IMAGES" "$REGISTRY" "$INSTALL_DIR"
    : > "$ENGINE_LOG"
    : > "$INSTALL_DIR/.env"
}
publish() { printf 'new %s %s\n' "$1" "$2" > "$REGISTRY/$(file_of "$published")"; }
have() { printf '%s %s linux/amd64\n' "$2" "$3" > "$IMAGES/$(file_of "$1")"; }
local_id() { cut -d' ' -f1 "$IMAGES/$(file_of "$LOCAL_IMAGE")" 2>/dev/null || true; }
calls() { grep -c -- "$1" "$ENGINE_LOG" || true; }
expect_build() {
    [[ "$(calls "^built with revision $COMMIT$")" == 1 ]] || fail "$1: the image was not built on the host"
}
expect_no_build() {
    [[ "$(calls '^built with')" == 0 ]] || fail "$1: the image was built on the host"
}

# --- The published image for the commit is used -------------------------------

for engine in docker podman; do
    container_engine=$engine
    reset_host
    publish "$COMMIT" linux/amd64
    have "$LOCAL_IMAGE" old "$OTHER_COMMIT"
    prepare_image >/dev/null
    expect_no_build "$engine, published image"
    [[ "$(local_id)" == new ]] || fail "$engine: the published image is not the one Compose runs"
    [[ ! -e "$IMAGES/$(file_of "$published")" ]] || fail "$engine: the registry name was left behind"

    # The replaced image goes only when asked, after the health check.
    [[ "$(calls '^image rm old$')" == 0 ]] || fail "$engine: the old image was removed before the swap"
    remove_replaced_image
    [[ "$(calls '^image rm old$')" == 1 ]] || fail "$engine: the replaced image was not removed"

    # A second run finds it and asks the registry for nothing.
    : > "$ENGINE_LOG"
    prepare_image >/dev/null
    expect_no_build "$engine, image already present"
    [[ "$(calls '^pull ')" == 0 ]] || fail "$engine: an image already present was pulled again"
    remove_replaced_image
    [[ "$(calls '^image rm')" == 0 ]] || fail "$engine: the image in use was removed"
done
container_engine=docker

# An old image the operator tagged stays.
reset_host
publish "$COMMIT" linux/amd64
have "$LOCAL_IMAGE" old "$OTHER_COMMIT"
have keep:me old "$OTHER_COMMIT"
prepare_image >/dev/null
remove_replaced_image
[[ "$(calls '^image rm old$')" == 0 ]] || fail 'an image the operator tagged was removed'

# One loaded by hand (make image-commit) needs no registry.
reset_host
have "$published" loaded "$COMMIT"
prepare_image >/dev/null
expect_no_build 'loaded image'
[[ "$(local_id)" == loaded && "$(calls '^pull ')" == 0 ]] || fail 'an image loaded by hand was not used'

# An ARM server takes the ARM image.
reset_host
publish "$COMMIT" linux/arm64
FAKE_MACHINE=aarch64 prepare_image >/dev/null
expect_no_build 'arm64 server'

# --- Anything else is built on the host ---------------------------------------

reset_host
prepare_image >/dev/null 2>&1
expect_build 'nothing published'

reset_host
publish "$OTHER_COMMIT" linux/amd64
prepare_image >/dev/null
expect_build 'an image from another commit under this tag'
[[ -z "$(local_id)" ]] || fail 'an image from another commit was accepted'

reset_host
publish "$COMMIT" linux/arm64
prepare_image >/dev/null
expect_build 'an image for another architecture'

reset_host
publish "$COMMIT" linux/amd64
SLOWMEET_BUILD_ON_HOST=yes prepare_image >/dev/null
expect_build 'SLOWMEET_BUILD_ON_HOST=yes'

reset_host
publish "$COMMIT" linux/amd64
printf 'COMPOSE_FILE=docker-compose.yml:custom.yml\n' > "$INSTALL_DIR/.env"
prepare_image >/dev/null
expect_build "an operator's own Compose file"

reset_host
publish "$COMMIT" linux/amd64
printf 'COMPOSE_FILE=docker-compose.yml:deploy/compose.turn.yml:deploy/compose.host-network.yml\n' > "$INSTALL_DIR/.env"
prepare_image >/dev/null
expect_no_build 'the shipped Compose overrides'

# A failed build stops the installer and leaves the current image alone.
reset_host
have "$LOCAL_IMAGE" old "$OTHER_COMMIT"
status=0
(set -e; export FAKE_BUILD_STATUS=1; prepare_image; echo survived > "$TEMP_DIR/survived") >/dev/null 2>&1 &
wait "$!" || status=$?
[[ "$status" != 0 && ! -e "$TEMP_DIR/survived" ]] || fail 'a failed build did not stop the installer'
[[ "$(local_id)" == old ]] || fail 'a failed build replaced the current image'

# --- Waiting for an image that is still being built ----------------------------

reset_host
publish "$COMMIT" linux/amd64
printf 2 > "$REGISTRY/after"
SLOWMEET_IMAGE_WAIT=60 prepare_image >/dev/null 2>&1
expect_no_build 'SLOWMEET_IMAGE_WAIT'
[[ "$(calls '^pull ')" == 3 ]] || fail 'SLOWMEET_IMAGE_WAIT did not keep asking for the image'

if (SLOWMEET_IMAGE_WAIT=soon fetch_prebuilt_image "$PREBUILT_IMAGE:none" "$COMMIT") >/dev/null 2>&1; then
    fail 'SLOWMEET_IMAGE_WAIT accepted a value that is not a number'
fi

# --- Compose runs the image under the name the installer prepares ---------------

for compose_file in docker-compose.yml podman-compose.yml; do
    grep -Fxq "    image: $LOCAL_IMAGE" "$compose_file" || fail "$compose_file does not run $LOCAL_IMAGE"
done

printf 'Installer image checks passed.\n'
