#!/bin/sh
# Install or update Rclone UI to its latest stable release, or uninstall it.
set -eu

fail() {
    echo "Rclone UI: $*" >&2
    exit 1
}

fetch() {
    curl -q --proto '=https' -fsSL --retry 3 -o "$2" "$1"
}

logo() {
    printf '%s\n' \
        "  $1      ▄██████▄" \
        "      ▄███▀  ▀███▄${esc}[25G${reset}${bold}Rclone ${blue}UI${reset}  ${muted}Installer" \
        "  $1    ███      ███${esc}[25G${reset}$platform" \
        "  $2  ▄█████▄$1   ▄███$3▄" \
        "  $2 ███▀▀▀▀▀$1  ▀██▀$3███" \
        "  $2███$3    ▄██▄    ▀███" \
        "  $2▀██▄$3    ▀██▄   ▄██▀" \
        "  $2 ▀███▄▄▄▄$3▀███▄▄██▀" \
        "  $2   ▀████▀$3  ▀████▀${reset}"
}

next_frame() {
    sleep 0.09
    printf '\033[9A'
    logo "$@"
}

can_animate() {
    [ "${TERM:-dumb}" != dumb ] && [ -z "${NO_COLOR:-}${CI:-}" ] || return 1
    case ${LC_ALL:-${LC_CTYPE:-${LANG:-}}} in
        *[Uu][Tt][Ff]*8*) ;;
        *) return 1 ;;
    esac
    size=$(stty size 2>/dev/null) || return 1
    [ "${size% *}" -ge 12 ] && [ "${size#* }" -ge 72 ]
}

banner() {
    animated=false
    spinner=
    # With curl | sh, stdin is the script, so stty reads the terminal from stdout.
    if [ ! -t 1 ] || ! can_animate <&1; then
        echo "Rclone UI Installer | $platform"
        return
    fi
    # Errors go to a file until the end, so they do not move the panel.
    exec 3>&2 2>"$work/diagnostics"
    animated=true
    # Typed keys must not echo, because they move the cursor and break the panel.
    { tty_mode=$(stty -g); stty -echo; } <&1
    esc=$(printf '\033')
    reset="${esc}[0m" bold="${esc}[1m" muted="${esc}[38;5;245m"
    shadow="${esc}[38;5;239m"
    # The colors of rclone's logo_symbol_color.svg: top, left and right.
    light="${esc}[38;2;180;227;249m"
    dark="${esc}[38;2;63;121;173m"
    blue="${esc}[38;2;112;202;242m"
    printf '\033[?25l\n'
    logo "$shadow" "$shadow" "$shadow"
    # Move a highlight around the three arrows.
    left=$shadow
    for right in "$shadow" "$blue"; do
        next_frame "$light" "$left" "$right"
        next_frame "$blue" "$light" "$right"
        next_frame "$blue" "$dark" "$light"
        left=$dark
    done
    next_frame "$light" "$dark" "$blue"
}

# Write $2 on line $1 of the panel, right of the logo.
status() {
    up=$((10 - $1))
    printf '\033[%sA\033[25G\033[K%s\033[0m\033[%sB\r' "$up" "$2" "$up"
}

animate() {
    tick=0
    size=
    while :; do
        for dot in ⠋ ⠙ ⠹ ⠸ ⠼ ⠴ ⠦ ⠧ ⠇ ⠏; do
            bar=
            for i in 0 1 2 3 4 5 6 7 8 9 10 11; do
                case $((tick % 16 - i)) in
                    0) bar=$bar$light'━' ;;
                    1|2) bar=$bar$blue'━' ;;
                    3) bar=$bar$dark'━' ;;
                    *) bar=$bar$shadow'─' ;;
                esac
            done
            if [ -f "$2" ] && [ $((tick % 4)) -eq 0 ]; then
                bytes=$(wc -c < "$2")
                size="  $((bytes / 1000000)) MB"
            fi
            status "$line" "$blue$dot  $reset$1  $bar$muted$size"
            tick=$((tick + 1))
            sleep 0.09
        done
    done
}

step() {
    if ! $animated; then
        echo "$2..."
        return
    fi
    line=$(($1 + 4))
    animate "$2" "${3:-}" &
    spinner=$!
}

stop_spinner() {
    kill "$spinner" 2>/dev/null || true
    wait "$spinner" 2>/dev/null || true
    spinner=
}

finish_step() {
    if $animated; then
        stop_spinner
        status "$line" "${blue}✓  ${reset}$1"
    fi
}

interactive() {
    [ -t 1 ] && [ -z "${CI:-}" ] && (exec </dev/tty) 2>/dev/null
}

choose() {
    action=install
    [ -n "$installed" ] || return 0
    if ! interactive; then
        $animated || echo "$installed"
        return
    fi
    if $animated; then
        menu
    else
        ask
    fi
    case $choice in
        2) action=uninstall ;;
        3) action=cancel ;;
    esac
}

menu() {
    status 4 "$installed"
    status 9 "${muted}↑↓ Navigate   Enter Select"
    stty -icanon -isig min 3 time 1 </dev/tty
    cr=$(printf '\r') ctrl_c=$(printf '\003')
    choice=1
    while :; do
        n=1
        for label in 'Update / Reinstall' Uninstall Cancel; do
            if [ "$n" = "$choice" ]; then
                status $((n + 4)) "${blue}❯  $reset$bold$label"
            else
                status $((n + 4)) "   $muted$label"
            fi
            n=$((n + 1))
        done
        key=$(dd bs=3 count=1 </dev/tty 2>/dev/null)
        case $key in
            "$esc[A"|"${esc}OA"|k) choice=$(( (choice + 1) % 3 + 1 )) ;;
            "$esc[B"|"${esc}OB"|j) choice=$((choice % 3 + 1)) ;;
            ''|"$cr") break ;;
            "$esc"|"$ctrl_c"|q) choice=3; break ;;
        esac
    done
    stty icanon isig </dev/tty
    for n in 4 5 6 7 9; do
        status "$n" ''
    done
}

ask() {
    printf '%s\n1) Update / Reinstall\n2) Uninstall\n3) Cancel\n' "$installed"
    while :; do
        printf 'Choose 1, 2 or 3 [1]: '
        if ! read -r choice </dev/tty; then
            echo
            choice=3
        fi
        case ${choice:=1} in
            1|2|3) return ;;
        esac
    done
}

# Stage beside the destination, so the final move is a rename on one filesystem.
stage() {
    mkdir -p "${target%/*}"
    work=$(mktemp -d "${target%/*}/.rcui.XXXXXXXX")
    trap cleanup EXIT
    banner
}

cleanup() {
    # Writes to a closed terminal fail. Continue, so the staging folder is always removed.
    set +e
    if [ -n "${tty_mode:-}" ]; then
        stty "$tty_mode" <&1
    fi
    if ${animated:-false}; then
        if [ -n "$spinner" ]; then
            stop_spinner
            status "$line" "${esc}[38;5;203m✗  ${reset}$stopped"
        fi
        printf '\033[0m\033[?25h'
        exec 2>&3 3>&-
        cat "$work/diagnostics" >&2
    fi
    # If replacing the Mac app failed, put the previous one back.
    if [ -e "$work/previous.app" ] && [ ! -e "$target" ]; then
        mv "$work/previous.app" "$target" || return 1
    fi
    rm -rf "$work"
}

setup_mac() {
    # A shell under Rosetta reports x86_64 on Apple Silicon.
    if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
        arch=arm64
    fi
    case $arch in
        arm64) cpu='Apple Silicon' ;;
        x86_64) arch=x64; cpu=Intel ;;
        *) fail "Unsupported macOS architecture: $arch" ;;
    esac
    platform="macOS / $cpu"
    dir=/Applications
    if [ ! -w "$dir" ] || [ -d "$HOME/Applications/Rclone UI.app" ]; then
        dir="$HOME/Applications"
    fi
    target="$dir/Rclone UI.app"
    if [ -d "$target" ]; then
        version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$target/Contents/Info.plist" 2>/dev/null) ||
            version=
        installed="Rclone UI ${version:+$version }is already installed."
    fi
}

install_mac() {
    step 1 Downloading "$work/app.tar.gz"
    fetch "$releases/latest/download/Rclone-UI-macos-$arch.app.tar.gz" "$work/app.tar.gz"
    finish_step 'Downloaded Rclone UI'

    step 2 Verifying
    tar -xzf "$work/app.tar.gz" -C "$work" 'Rclone UI.app'
    # The = makes codesign read the requirement as text, not as the path of a file.
    codesign --verify --strict -R='identifier "org.rclone.ui" and anchor apple generic' "$work/Rclone UI.app"
    spctl --assess --type execute "$work/Rclone UI.app" || fail 'macOS rejected the downloaded app.'
    finish_step 'Signature verified'

    step 3 Installing
    if [ -e "$target" ]; then
        mv "$target" "$work/previous.app"
    fi
    mv "$work/Rclone UI.app" "$target"
    finish_step 'Installation complete'
    hint='Open Rclone UI from Applications.'
}

uninstall_mac() {
    step 1 Uninstalling
    # The app's rclone link stays when /usr/local/bin needs an administrator.
    link=/usr/local/bin/rclone
    if [ -L "$link" ] && [ -w "${link%/*}" ] && [ "$link" -ef "$target/Contents/MacOS/rcui" ]; then
        rm -f "$link" "$HOME/Library/Application Support/org.rclone.ui/bin/rclone"
    fi
    mv "$target" "$work/removed.app"
    finish_step 'Rclone UI uninstalled'
}

setup_linux() {
    case $arch in
        x86_64|amd64) arch=x86_64 ;;
        aarch64|arm64) arch=aarch64 ;;
        *) fail "Unsupported Linux architecture: $arch" ;;
    esac
    platform="Linux / $arch"
    target="$HOME/.local/bin/rcui"
    data=${XDG_DATA_HOME:-"$HOME/.local/share"}
    icon="$data/icons/hicolor/256x256/apps/org.rclone.ui.png"
    # Escape the path for a quoted Exec argument, the same way as app/deeplink's QuoteExec.
    exe=$(printf '%s\n' "$target" | sed 's/[\\"`$]/\\&/g; s/\\/\\\\/g; s/%/%%/g')
    if [ -f "$target" ]; then
        installed='Rclone UI is already installed.'
    fi
}

install_linux() {
    command -v python3 >/dev/null || fail 'Install python3 to read the release checksums.'
    [ ! -d "$target" ] || fail "$target is a directory."

    step 1 Downloading "$work/rcui"
    # AppImages have no code signature. Take the tag and the SHA-256 from one release.
    asset="Rclone-UI-linux-$arch.AppImage"
    fetch https://api.github.com/repos/rclone/rclone-ui/releases/latest "$work/release.json"
    python3 -I -c '
import json, sys
release = json.load(sys.stdin)
for asset in release["assets"]:
    if asset["name"] == sys.argv[1] and asset.get("digest"):
        print(release["tag_name"], asset["digest"])
        break
else:
    sys.exit("No release checksum found for " + sys.argv[1])
' "$asset" < "$work/release.json" > "$work/asset"
    read -r tag digest < "$work/asset"
    fetch "$releases/download/$tag/$asset" "$work/rcui"
    finish_step "Downloaded $tag"

    step 2 Verifying
    hash=$(sha256sum < "$work/rcui")
    [ "sha256:${hash%% *}" = "$digest" ] || fail 'AppImage checksum mismatch.'
    finish_step 'SHA-256 verified'

    step 3 Installing
    chmod 755 "$work/rcui"
    mkdir -p "${icon%/*}" "$data/applications"
    fetch "https://raw.githubusercontent.com/rclone/rclone-ui/$tag/build/linux/icons/256x256.png" "$work/org.rclone.ui.png"
    cat > "$work/org.rclone.ui.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=Rclone UI
Exec="$exe" %u
Icon=org.rclone.ui
Terminal=false
Categories=Utility;
StartupWMClass=org.rclone.ui
MimeType=x-scheme-handler/rclone;
EOF
    mv -f "$work/rcui" "$target"
    mv -f "$work/org.rclone.ui.png" "$icon"
    mv -f "$work/org.rclone.ui.desktop" "$data/applications/"
    finish_step 'Installation complete'
    hint='Open Rclone UI from your app menu or run ~/.local/bin/rcui.'
}

# Remove the app's links and entries only when they start this AppImage. Check the rclone link on
# PATH first, because it points to the link in the data folder.
uninstall_linux() {
    step 1 Uninstalling
    for link in "$HOME/.local/bin/rclone" "$data/org.rclone.ui/bin/rclone"; do
        if [ -L "$link" ] && [ "$link" -ef "$target" ]; then
            rm -f "$link"
        fi
    done
    for entry in "$data/applications/org.rclone.ui.desktop" "$data/applications/org.rclone.ui-handler.desktop" \
        "${XDG_CONFIG_HOME:-$HOME/.config}/autostart/org.rclone.ui.desktop"; do
        if grep -qsF "Exec=\"$exe\"" "$entry"; then
            rm -f "$entry"
        fi
    done
    rm -f "$target" "$icon"
    finish_step 'Rclone UI uninstalled'
}

main() {
    releases=https://github.com/rclone/rclone-ui/releases
    arch=$(uname -m)
    installed=
    trap 'exit 1' HUP INT TERM
    case $(uname -s) in
        Darwin) os=mac ;;
        Linux) os=linux ;;
        *) fail 'This installer supports macOS and Linux. On Windows, use install.ps1.' ;;
    esac
    "setup_$os"
    stage
    choose
    case $action in
        install)
            stopped='Installation stopped'
            "install_$os"
            summary="Installed Rclone UI at $target"
            ;;
        uninstall)
            stopped='Uninstall stopped'
            "uninstall_$os"
            hint='Your settings and remotes are kept.'
            summary="Uninstalled Rclone UI. $hint"
            ;;
        cancel)
            hint='Nothing was changed.'
            summary=$hint
            ;;
    esac
    if $animated; then
        printf '\n  %s→%s  %s\n\n' "$blue" "$reset" "$hint"
    else
        echo "$summary"
    fi
}

main
