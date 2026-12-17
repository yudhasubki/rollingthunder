#!/usr/bin/env bash
set -euo pipefail

REPO="${ROLLINGTHUNDER_REPO:-yudhasubki/rollingthunder}"
VERSION="${ROLLINGTHUNDER_VERSION:-}"
INSTALL_DIR="${ROLLINGTHUNDER_INSTALL_DIR:-$HOME/.local/bin}"

log() {
	printf '[rollingthunder] %s\n' "$*"
}

fail() {
	printf '[rollingthunder] error: %s\n' "$*" >&2
	exit 1
}

need_cmd() {
	command -v "$1" >/dev/null 2>&1 || fail "required command not found: $1"
}

detect_os() {
	case "$(uname -s)" in
		Linux) printf 'linux' ;;
		Darwin) printf 'darwin' ;;
		*) fail "unsupported operating system: $(uname -s) (use install.ps1 or install.cmd on Windows)" ;;
	esac
}

detect_arch() {
	case "$(uname -m)" in
		x86_64 | amd64) printf 'amd64' ;;
		arm64 | aarch64) printf 'arm64' ;;
		*) fail "unsupported architecture: $(uname -m)" ;;
	esac
}

resolve_latest_tag() {
	local effective_url tag
	effective_url="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")" ||
		fail "could not resolve latest release from https://github.com/${REPO}/releases/latest"
	tag="${effective_url##*/}"
	if [[ -z "$tag" || "$tag" == "latest" || "$tag" == "releases" ]]; then
		fail "no published GitHub release found for ${REPO}"
	fi
	printf '%s' "$tag"
}

verify_sha256() {
	local file="$1"
	local checksums="$2"
	local asset_name="$3"
	local expected actual

	expected="$(awk -v name="$asset_name" '$2 == name || $2 == ("*" name) { print $1; exit }' "$checksums")"
	if [[ -z "$expected" ]]; then
		fail "checksum entry for ${asset_name} was not found in SHA256SUMS"
	fi

	if command -v sha256sum >/dev/null 2>&1; then
		actual="$(sha256sum "$file" | awk '{ print $1 }')"
	elif command -v shasum >/dev/null 2>&1; then
		actual="$(shasum -a 256 "$file" | awk '{ print $1 }')"
	else
		fail "neither sha256sum nor shasum is available to verify SHA256 checksum"
	fi

	if [[ "$actual" != "$expected" ]]; then
		fail "SHA256 mismatch for ${asset_name} (expected ${expected}, got ${actual})"
	fi
	log "Verified SHA256 checksum for ${asset_name}"
}

install_linux() {
	local archive="$1"
	local tmpdir="$2"
	local target_bin="${INSTALL_DIR}/rollingthunder"
	local desktop_dir="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
	local icon_dir="${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/256x256/apps"
	local icon_line=""

	tar -xzf "$archive" -C "$tmpdir"
	[[ -f "${tmpdir}/rollingthunder" ]] || fail "rollingthunder binary not found in archive"

	mkdir -p "$INSTALL_DIR"
	install -m 0755 "${tmpdir}/rollingthunder" "$target_bin"
	log "Installed binary to ${target_bin}"

	if [[ -f "${tmpdir}/rollingthunder.png" ]]; then
		mkdir -p "$icon_dir"
		install -m 0644 "${tmpdir}/rollingthunder.png" "${icon_dir}/rollingthunder.png"
		icon_line="Icon=rollingthunder"
	fi

	mkdir -p "$desktop_dir"
	cat >"${desktop_dir}/rollingthunder.desktop" <<EOF
[Desktop Entry]
Name=Rolling Thunder
Comment=Cross-platform SQL database studio
Exec=${target_bin}
${icon_line}
Terminal=false
Type=Application
Categories=Development;Database;
EOF

	if [[ ":$PATH:" != *":${INSTALL_DIR}:"* ]]; then
		log "Add ${INSTALL_DIR} to your PATH to run 'rollingthunder' from anywhere:"
		printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
	fi

	log "Done! Launch with: rollingthunder"
}

install_macos() {
	local archive="$1"
	local tmpdir="$2"
	local apps_dir="/Applications"
	local app_name="RollingThunder.app"
	local target_app target_bin

	ditto -x -k "$archive" "$tmpdir"
	[[ -d "${tmpdir}/${app_name}" ]] || fail "${app_name} not found in archive"

	if [[ ! -w "$apps_dir" ]]; then
		apps_dir="${HOME}/Applications"
		mkdir -p "$apps_dir"
	fi

	target_app="${apps_dir}/${app_name}"
	rm -rf "$target_app"
	mv "${tmpdir}/${app_name}" "$target_app"
	log "Installed ${app_name} to ${target_app}"

	mkdir -p "$INSTALL_DIR"
	target_bin="${INSTALL_DIR}/rollingthunder"
	ln -sf "${target_app}/Contents/MacOS/rollingthunder" "$target_bin"
	log "Linked CLI launcher at ${target_bin}"

	if [[ ":$PATH:" != *":${INSTALL_DIR}:"* ]]; then
		log "Add ${INSTALL_DIR} to your PATH to launch from terminal:"
		printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
	fi

	log "Note: macOS builds are currently unsigned. On first launch, run:"
	printf '  xattr -dr com.apple.quarantine "%s"\n' "$target_app"
	log "Done! Launch from Applications or run: open -a RollingThunder"
}

WORK_TMPDIR=""

cleanup() {
	if [[ -n "${WORK_TMPDIR:-}" ]]; then
		rm -rf "$WORK_TMPDIR"
	fi
}

main() {
	need_cmd curl
	need_cmd awk

	local os arch tag version asset base_url
	os="$(detect_os)"
	arch="$(detect_arch)"

	if [[ "$os" == "linux" && "$arch" != "amd64" ]]; then
		fail "prebuilt Linux binaries are currently available for amd64 (detected ${arch})"
	fi

	if [[ "$os" == "linux" ]]; then
		need_cmd tar
		need_cmd install
	else
		need_cmd ditto
	fi

	if [[ -z "$VERSION" ]]; then
		tag="$(resolve_latest_tag)"
	else
		tag="$VERSION"
		[[ "$tag" == v* ]] || tag="v${tag}"
	fi
	version="${tag#v}"

	if [[ "$os" == "linux" ]]; then
		asset="rollingthunder_${version}_linux_${arch}.tar.gz"
	else
		asset="rollingthunder_${version}_darwin_${arch}.zip"
	fi

	base_url="https://github.com/${REPO}/releases/download/${tag}"
	WORK_TMPDIR="$(mktemp -d)"
	trap cleanup EXIT

	log "Downloading Rolling Thunder ${tag} (${os}/${arch})..."
	curl -fsSL "${base_url}/${asset}" -o "${WORK_TMPDIR}/${asset}" ||
		fail "failed to download ${base_url}/${asset}"
	curl -fsSL "${base_url}/SHA256SUMS" -o "${WORK_TMPDIR}/SHA256SUMS" ||
		fail "failed to download ${base_url}/SHA256SUMS"

	verify_sha256 "${WORK_TMPDIR}/${asset}" "${WORK_TMPDIR}/SHA256SUMS" "$asset"

	if [[ "$os" == "linux" ]]; then
		install_linux "${WORK_TMPDIR}/${asset}" "$WORK_TMPDIR"
	else
		install_macos "${WORK_TMPDIR}/${asset}" "$WORK_TMPDIR"
	fi
}

main "$@"
