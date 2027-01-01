#!/bin/sh
# Install or upgrade Rally on a machine.
#
# Run this script manually in a terminal (never as a rally subcommand):
#   sh scripts/setup-machine.sh [options]
#
# Options:
#   --server <url>          Add an approved server URL (http(s)://host[:port]) to ~/.config/rally/servers.
#                           Repeatable.
#   --key-file <file>       Store the server opening key for the immediately preceding --server in
#                           ~/.config/rally/keys (mode 0600). Omit on machines that should only join rounds.
#   --version <ver>         Release version to install (default: value in repo VERSION file).
#   --release-base <url>    Base URL for downloading release artifacts
#                           (default: https://github.com/DoNotBugPlz/rally/releases/download).
#   --bin-file <path>       Install a local pre-downloaded rally binary instead of downloading.
#   --ref <branch>          Git ref when installing harness plugins (default: main).
#   --dry-run               Print planned actions without changing files or making network calls.
#   -h, --help              Show this help text.
#
# Supported platforms: darwin-arm64, darwin-amd64, linux-amd64, linux-arm64 (Windows is not supported yet).
# Requires POSIX sh (works with dash and macOS sh). python3 is used to update JSON settings safely.
set -u

repo=DoNotBugPlz/rally
git_url="https://github.com/${repo}.git"
market=rally
script_dir=$(cd "$(dirname "$0")" && pwd -P)
default_release_base="https://github.com/${repo}/releases/download"
release_base="${default_release_base}"
bin_file=""
version=""
if [ -f "${script_dir}/../VERSION" ]; then
  version=$(tr -d ' \n\r\t' < "${script_dir}/../VERSION")
fi
ref=main
dry=0
servers=""
keyed=""
last_server=""
nl='
'
failed=0
todo=""
backup_dir="${HOME}/.config/rally/backup/$(date +%Y%m%d-%H%M%S)"
claude_home=${CLAUDE_CONFIG_DIR:-${HOME}/.claude}
codex_home=${CODEX_HOME:-${HOME}/.codex}
codex_rules="${codex_home}/rules/rally.rules"
codex_rule='prefix_rule(pattern=["rally"], decision="allow")'
install_dir="${HOME}/.local/bin"
rally_bin="${install_dir}/rally"

usage() {
  sed -n '/^# Run this script/,/^# Requires POSIX/p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
}

say() { printf '%s\n' "$*"; }
note() { todo="${todo}
- $*"; }
fail() { say "  x $*"; failed=1; }

run() {
  if [ "${dry}" = 1 ]; then
    say "  + $*"
    return 0
  fi
  "$@"
}

tree_pids() {
  for c in $(pgrep -P "$1" 2>/dev/null); do tree_pids "${c}"; done
  echo "$1"
}

stop_tree() {
  pids=$(tree_pids "$1")
  # shellcheck disable=SC2086
  kill -TERM ${pids} 2>/dev/null
  sleep 2
  # shellcheck disable=SC2086
  kill -KILL ${pids} 2>/dev/null
  wait "$1" 2>/dev/null
}

limited() {
  secs=$1; shift
  "$@" &
  pid=$!
  i=0
  while kill -0 "${pid}" 2>/dev/null; do
    if [ "${i}" -ge "${secs}" ]; then
      stop_tree "${pid}"
      say "  timed out after ${secs}s; stopped"
      return 124
    fi
    sleep 1
    i=$((i + 1))
  done
  wait "${pid}"
}

with_timeout() {
  secs=$1; shift
  tmpf=$(mktemp) || { out="cannot create temp file"; return 1; }
  "$@" > "${tmpf}" 2>&1 &
  pid=$!
  i=0
  while kill -0 "${pid}" 2>/dev/null; do
    if [ "${i}" -ge "${secs}" ]; then
      stop_tree "${pid}"
      out="no response after ${secs}s"
      rm -f "${tmpf}"
      return 124
    fi
    sleep 1
    i=$((i + 1))
  done
  wait "${pid}"
  rc=$?
  out=$(cat "${tmpf}")
  rm -f "${tmpf}"
  return "${rc}"
}

retry() {
  if [ "${dry}" = 1 ]; then run "$@"; return 0; fi
  n=1
  while :; do
    limited 300 "$@" && return 0
    [ "${n}" -ge 3 ] && return 1
    n=$((n + 1))
    say "  retry ${n}: $*"
    sleep 3
  done
}

backup() {
  [ "${dry}" = 1 ] && return 0
  for b in "$@"; do
    [ -f "${b}" ] || continue
    dest="${backup_dir}/$(printf '%s' "${b}" | sed 's#^/##; s#/#__#g')"
    [ -e "${dest}" ] && continue
    (umask 077 && mkdir -p "${backup_dir}") && chmod 700 "${HOME}/.config/rally/backup" "${backup_dir}" \
      && cp -p "${b}" "${dest}" || return 1
  done
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    return 1
  fi
}

fetch() {
  url=$1 dest=$2
  if command -v curl >/dev/null 2>&1; then
    case "${url}" in
      https://*) curl -q -fsSL --proto '=https' --max-redirs 5 --connect-timeout 15 --max-time 300 -o "${dest}" "${url}" ;;
      http://*)
        # Only permitted when user explicitly passes --release-base with http:// (e.g. local mirror / tests).
        [ "${release_base}" != "${default_release_base}" ] || return 1
        curl -q -fsSL --max-redirs 5 --connect-timeout 15 --max-time 300 -o "${dest}" "${url}"
        ;;
      *) return 1 ;;
    esac
  elif command -v wget >/dev/null 2>&1; then
    case "${url}" in
      https://*) wget -q --max-redirect=5 --timeout=300 -O "${dest}" "${url}" ;;
      http://*)
        [ "${release_base}" != "${default_release_base}" ] || return 1
        wget -q --max-redirect=5 --timeout=300 -O "${dest}" "${url}"
        ;;
      *) return 1 ;;
    esac
  else
    say "  neither curl nor wget is available" >&2
    return 1
  fi
}

valid_version() {
  printf '%s\n' "$1" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'
}

basic_server_check() {
  case "$1" in
    *[[:space:]]*) return 1 ;;
  esac
  printf '%s\n' "$1" | grep -Eq '^https?://[^/@?#]+$'
}

install_binary() {
  say "== Binary (${rally_bin})"
  if [ -n "${bin_file}" ]; then
    if [ ! -f "${bin_file}" ] || [ ! -r "${bin_file}" ]; then
      fail "binary file ${bin_file} does not exist or is unreadable"
      return 1
    fi
    if [ "${dry}" = 1 ]; then
      say "  + install ${bin_file} -> ${rally_bin}"
      return 0
    fi
    if ! backup "${rally_bin}"; then
      fail "failed to back up existing ${rally_bin}; leaving it untouched"
      return 1
    fi
    mkdir -p "${install_dir}" || { fail "cannot create ${install_dir}"; return 1; }
    tmpb=$(mktemp "${install_dir}/.rally-XXXXXX") || { fail "cannot create temp file in ${install_dir}"; return 1; }
    if cp "${bin_file}" "${tmpb}" && chmod 755 "${tmpb}" && mv -f "${tmpb}" "${rally_bin}"; then
      say "  installed from ${bin_file}"
      return 0
    fi
    rm -f "${tmpb}"
    fail "failed to install ${bin_file} to ${rally_bin}"
    return 1
  fi

  if [ -z "${version}" ] || ! valid_version "${version}"; then
    fail "invalid version ${version:-<empty>} (expected e.g. 0.1.0)"
    return 1
  fi
  base="${release_base%/}/v${version}"
  asset="rally-${bin_target}"
  sums_url="${base}/checksums.txt"
  bin_url="${base}/${asset}"
  if [ "${dry}" = 1 ]; then
    say "  + download ${sums_url}"
    say "  + download ${bin_url}"
    say "  + verify SHA256 and install -> ${rally_bin}"
    return 0
  fi

  dl_dir=$(mktemp -d) || { fail "cannot create temp directory"; return 1; }
  if ! fetch "${sums_url}" "${dl_dir}/checksums.txt"; then
    rm -rf "${dl_dir}"
    fail "failed to download ${sums_url}"
    return 1
  fi
  expected=$(awk -v f="${asset}" '$2 == f || $2 == "*"f { print tolower($1); exit }' "${dl_dir}/checksums.txt")
  if ! printf '%s\n' "${expected}" | grep -Eq '^[0-9a-f]{64}$'; then
    rm -rf "${dl_dir}"
    fail "checksums.txt does not contain a valid SHA256 entry for ${asset}"
    return 1
  fi
  if ! fetch "${bin_url}" "${dl_dir}/${asset}"; then
    rm -rf "${dl_dir}"
    fail "failed to download ${bin_url}"
    return 1
  fi
  actual=$(sha256_of "${dl_dir}/${asset}" | tr 'A-F' 'a-f')
  if [ -z "${actual}" ]; then
    rm -rf "${dl_dir}"
    fail "neither sha256sum nor shasum is available to verify ${asset}"
    return 1
  fi
  if [ "${actual}" != "${expected}" ]; then
    rm -rf "${dl_dir}"
    fail "SHA256 mismatch for ${asset}: expected ${expected}, got ${actual} (existing binary untouched)"
    return 1
  fi
  if ! backup "${rally_bin}"; then
    rm -rf "${dl_dir}"
    fail "failed to back up existing ${rally_bin}; leaving it untouched"
    return 1
  fi
  mkdir -p "${install_dir}" || { rm -rf "${dl_dir}"; fail "cannot create ${install_dir}"; return 1; }
  tmpb=$(mktemp "${install_dir}/.rally-XXXXXX") || { rm -rf "${dl_dir}"; fail "cannot create temp file in ${install_dir}"; return 1; }
  if cp "${dl_dir}/${asset}" "${tmpb}" && chmod 755 "${tmpb}" && mv -f "${tmpb}" "${rally_bin}"; then
    rm -rf "${dl_dir}"
    say "  installed ${asset} v${version} (SHA256 verified)"
    return 0
  fi
  rm -f "${tmpb}"
  rm -rf "${dl_dir}"
  fail "failed to move verified binary into ${rally_bin}"
  return 1
}

allow() {
  file=$1 rule=$2
  if [ "${dry}" = 1 ]; then
    say "  + ${file}: add \"${rule}\" to permissions.allow"
    return
  fi
  if ! command -v python3 >/dev/null 2>&1; then
    fail "python3 not found; cannot update ${file}"
    note "Add \"${rule}\" to permissions.allow in ${file}"
    return
  fi
  if ! backup "${file}"; then
    fail "failed to back up ${file}; leaving it untouched"
    note "Add \"${rule}\" to permissions.allow in ${file}"
    return
  fi
  python3 - "${file}" "${rule}" <<'EOF'
import json, os, sys, tempfile
path, rule = sys.argv[1:3]
path = os.path.realpath(path)
try:
    raw = open(path, encoding="utf-8").read() if os.path.exists(path) else "\n"
    d = json.loads(raw) if raw.strip() else {}
    if not isinstance(d, dict):
        raise ValueError
    perm = d.setdefault("permissions", {})
    if not isinstance(perm, dict):
        raise ValueError
    lst = perm.setdefault("allow", [])
    if not isinstance(lst, list) or not all(isinstance(x, str) for x in lst):
        raise ValueError
except ValueError:
    sys.exit(3)
if rule in lst:
    sys.exit(0)
lst.append(rule)
try:
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=os.path.dirname(path) or ".", prefix=".rally-setup-")
    with os.fdopen(fd, "w", encoding="utf-8") as out:
        out.write(json.dumps(d, ensure_ascii=False, indent=2) + ("\n" if raw.endswith("\n") else ""))
    if os.path.exists(path):
        os.chmod(tmp, os.stat(path).st_mode & 0o7777)
    os.replace(tmp, path)
except OSError as e:
    print(e, file=sys.stderr)
    sys.exit(4)
EOF
  case $? in
    0) ;;
    3) fail "${file} could not be parsed; leaving it untouched"
       note "Add \"${rule}\" to permissions.allow in ${file}" ;;
    *) fail "failed to write ${file}; original file untouched" ;;
  esac
}

codex_rule_add() {
  if [ "${dry}" = 1 ]; then
    say "  + ${codex_rules}: add ${codex_rule}"
    return
  fi
  if command -v python3 >/dev/null 2>&1; then
    rt=$(python3 -c 'import os,sys;print(os.path.realpath(sys.argv[1]))' "${codex_rules}" 2>/dev/null) || rt=${codex_rules}
  else
    rt=${codex_rules}
  fi
  if [ -f "${rt}" ] && grep -qxF "${codex_rule}" "${rt}"; then return; fi
  backup "${rt}" || { fail "failed to back up ${codex_rules}; leaving it untouched"; return; }
  if [ -f "${rt}" ] && [ -n "$(tail -c1 "${rt}")" ]; then printf '\n' >> "${rt}" || true; fi
  mkdir -p "$(dirname "${rt}")" && printf '%s\n' "${codex_rule}" >> "${rt}" \
    || fail "cannot write ${codex_rules}; Codex sessions may not run rally outside the sandbox"
}

read_key() {
  if [ ! -f "$1" ] || [ ! -r "$1" ]; then
    say "--key-file: $1 does not exist or is unreadable." >&2
    return 1
  fi
  key_val=$(cat "$1") || { say "--key-file: cannot read $1." >&2; return 1; }
  cr=$(printf '\r')
  key_val=${key_val%"${cr}"}
  if [ -z "${key_val}" ]; then
    say "--key-file: $1 is empty." >&2
    return 1
  fi
  if [ "$(LC_ALL=C tr -d '\000' < "$1" | wc -c)" != "$(wc -c < "$1")" ] \
    || [ "$(printf '%s' "${key_val}" | LC_ALL=C tr -d '!-~' | wc -c | tr -d ' ')" != 0 ]; then
    say "--key-file: key in $1 must contain only printable ASCII characters ('!' through '~')." >&2
    return 1
  fi
}

key_add() {
  addr=$(printf '%s' "$1" | LC_ALL=C tr 'A-Z' 'a-z')
  addr=${addr%/}
  (umask 077 && mkdir -p "${keys_dir}") || return 1
  tmpk=$(umask 077 && mktemp "${keys_dir}/.keys-XXXXXX") || return 1
  if [ -f "${keys_file}" ]; then
    LC_ALL=C awk -v a="${addr}" '{ n = tolower($1); sub(/\/$/, "", n) } n != a' "${keys_file}" > "${tmpk}" || { rm -f "${tmpk}"; return 1; }
  fi
  printf '%s %s\n' "${addr}" "$2" >> "${tmpk}" && chmod 600 "${tmpk}" && mv "${tmpk}" "${keys_file}" && return 0
  rm -f "${tmpk}"
  return 1
}

while [ $# -gt 0 ]; do
  prev_server=${last_server}
  last_server=""
  case "$1" in
    --server)
      [ $# -ge 2 ] || usage
      s=${2%/}
      if ! basic_server_check "${s}"; then
        say "Invalid --server URL $2: expected http(s)://host[:port]." >&2
        exit 2
      fi
      servers="${servers} ${s}"
      last_server=${s}
      shift 2 ;;
    --key-file)
      [ $# -ge 2 ] || usage
      if [ -z "${prev_server}" ]; then
        say "--key-file must immediately follow its matching --server flag." >&2
        exit 2
      fi
      read_key "$2" || exit 2
      keyed="${keyed}${prev_server} ${key_val}${nl}"
      shift 2 ;;
    --version)
      [ $# -ge 2 ] || usage
      version=${2#v}
      shift 2 ;;
    --release-base)
      [ $# -ge 2 ] || usage
      release_base=${2%/}
      shift 2 ;;
    --bin-file)
      [ $# -ge 2 ] || usage
      bin_file=$2
      shift 2 ;;
    --ref)
      [ $# -ge 2 ] || usage
      ref=$2
      shift 2 ;;
    --dry-run) dry=1; shift ;;
    -h | --help) usage ;;
    *) say "Unknown option: $1" >&2; usage ;;
  esac
done

case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) bin_target=darwin-arm64 ;;
  Darwin-x86_64 | Darwin-amd64) bin_target=darwin-amd64 ;;
  Linux-x86_64 | Linux-amd64) bin_target=linux-amd64 ;;
  Linux-aarch64 | Linux-arm64) bin_target=linux-arm64 ;;
  *)
    say "Unsupported platform ($(uname -s) $(uname -m)). Supported: darwin-arm64, darwin-amd64, linux-amd64, linux-arm64 (Windows is not supported yet)." >&2
    exit 1 ;;
esac

found=$(command -v rally 2>/dev/null || true)
if [ -n "${found}" ] && [ "${found}" != "${rally_bin}" ]; then
  say "Found another rally earlier in PATH: ${found} (expected ${rally_bin})." >&2
  say "Remove it or place ${install_dir} earlier in PATH, then re-run. Nothing changed." >&2
  exit 1
fi

install_binary || exit 1

claude=${RALLY_CLAUDE:-}
if [ -z "${claude}" ]; then
  claude=$(command -v claude 2>/dev/null || true)
fi
if [ -z "${claude}" ]; then
  for f in "${HOME}/Library/Application Support/Claude/claude-code/"*/*/claude.app/Contents/MacOS/claude; do
    [ -x "${f}" ] && claude=${f}
  done
fi
codex=$(command -v codex 2>/dev/null || true)
agy=$(command -v agy 2>/dev/null || true)

say "Detected CLIs: Claude Code=${claude:-none}, Codex=${codex:-none}, Antigravity=${agy:-none}"

if [ -z "${claude}${codex}${agy}" ]; then
  note "No supported harness CLI detected; installed rally binary and config only."
fi

claude_has() {
  lst=$("${claude}" plugin list 2>&1) || { say "${lst}"; return 2; }
  printf '%s\n' "${lst}" | grep -q "rally@${market}"
}
agy_has() {
  lst=$("${agy}" plugin list 2>&1) || { say "${lst}"; return 2; }
  printf '%s\n' "${lst}" | grep -q '^- rally '
}

if [ -n "${claude}" ]; then
  say "== Claude Code"
  if backup "${claude_home}/settings.json" "${claude_home}/plugins/known_marketplaces.json" "${claude_home}/plugins/installed_plugins.json"; then
    claude_has; h=$?
    if [ "${h}" = 2 ]; then
      fail "Claude Code could not list plugins; skipped"
    else
      [ "${h}" = 0 ] && run "${claude}" plugin uninstall --scope user "rally@${market}"
      "${claude}" plugin marketplace list 2>/dev/null | grep -q "${market}" \
        && run "${claude}" plugin marketplace remove --scope user "${market}"
      if [ -d "${claude_home}/plugins/cache/${market}" ] && { [ "${dry}" = 1 ] || { claude_has; [ $? = 1 ]; }; }; then
        run rm -rf "${claude_home}/plugins/cache/${market}"
      fi
      if retry "${claude}" plugin install rally --marketplace "${git_url}#${ref}"; then
        allow "${claude_home}/settings.json" "Bash(rally *)"
      else
        fail "failed to install Claude Code plugin"
      fi
    fi
  else
    fail "failed to back up Claude Code config; skipped"
  fi
fi

if [ -n "${codex}" ]; then
  say "== Codex"
  if backup "${codex_home}/config.toml" "${codex_rules}"; then
    if [ -d "${codex_home}/plugins/cache/${market}" ] || grep -q "^\[marketplaces\.${market}\]" "${codex_home}/config.toml" 2>/dev/null; then
      run codex plugin remove "rally@${market}" </dev/null || true
      run codex plugin marketplace remove "${market}" </dev/null || true
      [ -d "${codex_home}/plugins/cache/${market}" ] && run rm -rf "${codex_home}/plugins/cache/${market}"
    fi
    if retry codex plugin marketplace add "${repo}" --ref "${ref}" </dev/null; then
      if [ "${dry}" = 1 ]; then
        say "  + codex plugin add rally@${market}"
        codex_rule_add
      elif out=$(codex plugin add "rally@${market}" </dev/null 2>&1); then
        say "${out}"
        codex_rule_add
      else
        say "${out}"; fail "failed to install Codex plugin"
      fi
    else
      fail "failed to add Codex marketplace"
    fi
  else
    fail "failed to back up Codex config; skipped"
  fi
fi

if [ -n "${agy}" ]; then
  say "== Antigravity CLI"
  if backup "${HOME}/.gemini/antigravity-cli/settings.json"; then
    agy_has; h=$?
    if [ "${h}" = 2 ]; then
      fail "Antigravity CLI could not list plugins; skipped"
    else
      [ "${h}" = 0 ] && run "${agy}" plugin uninstall rally
      if retry "${agy}" plugin install "https://github.com/${repo}/tree/${ref}"; then
        allow "${HOME}/.gemini/antigravity-cli/settings.json" "command(rally)"
      else
        fail "failed to install Antigravity plugin"
      fi
    fi
  else
    fail "failed to back up Antigravity CLI config; skipped"
  fi
  note "Antigravity desktop app uses its own Global Permissions setting; add command(rally) there if needed."
fi

case ":${PATH}:" in
  *":${install_dir}:"*) ;;
  *) note "${install_dir} is not on PATH; add it in your shell profile and restart your terminal/harnesses." ;;
esac

if [ -n "${servers}" ]; then
  say "== Approved servers"
  list="${HOME}/.config/rally/servers"
  for s in ${servers}; do
    if [ -f "${list}" ] && grep -qxF "${s}" "${list}"; then
      say "  already listed: ${s}"
    elif [ "${dry}" = 1 ]; then
      say "  + add ${s} to ${list}"
    else
      if [ -s "${list}" ] && [ -n "$(tail -c1 "${list}")" ]; then printf '\n' >> "${list}"; fi
      if mkdir -p "${HOME}/.config/rally" && printf '%s\n' "${s}" >> "${list}"; then
        say "  added: ${s}"
      else
        fail "failed to write ${list}"
      fi
    fi
  done
fi

if [ -n "${keyed}" ]; then
  say "== Opening keys"
  keys_dir="${HOME}/.config/rally"
  keys_file="${keys_dir}/keys"
  rest=${keyed}
  while [ -n "${rest}" ]; do
    line=${rest%%"${nl}"*}
    rest=${rest#*"${nl}"}
    s=${line%% *}
    if [ "${dry}" = 1 ]; then
      say "  + save opening key for ${s} in ${keys_file} (mode 0600)"
    elif key_add "${s}" "${line#* }"; then
      say "  saved opening key for ${s}"
    else
      fail "failed to write ${keys_file}"
    fi
  done
fi

if [ "${dry}" = 0 ] && [ -x "${rally_bin}" ]; then
  say "== Check"
  say "  $("${rally_bin}" version)"
  for s in ${servers}; do
    with_timeout 15 "${rally_bin}" status --as "${s}/rounds/setup-check/setup-check"
    case "${out}" in
      *"server does not recognize this credential"*) say "  reachable: ${s}" ;;
      *) fail "cannot verify Rally server at ${s}: ${out}" ;;
    esac
  done
fi

if [ -n "${claude}${codex}${agy}" ]; then
  note "Restart any open harness sessions so newly installed plugins and permission rules take effect."
fi
if [ -d "${backup_dir}" ]; then
  say "Config backups saved in ${backup_dir}"
fi
if [ -n "${todo}" ]; then
  say ""
  say "Manual follow-ups:"
  say "${todo#?}"
fi
if [ "${failed}" = 1 ]; then
  say ""
  say "One or more steps failed; see above."
  exit 1
fi
