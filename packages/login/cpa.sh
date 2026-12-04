#!/usr/bin/env bash
# Called by init.lua. Keep compatible with the Bash 3.2 shipped by macOS.
set -euo pipefail
umask 077
export LC_ALL=C

fail() { printf '%s\n' "$*" >&2; exit 1; }

action=${1-}
client=${2-}
provider=${3-}
[[ $client =~ ^[1-9][0-9]*$ ]] || fail 'Invalid Tuse PID'
case $action in
  setup|start|finish) ;;
  login|logout)
    # These flags, success messages and auth filenames match CLIProxyAPI 8.1.8.
    case $provider in
      codex)       label=Codex;             token_glob='codex-*.json' ;;
      claude)      label=Claude;            token_glob='claude-*.json' ;;
      copilot)     label=Copilot;           token_glob='copilot-*.json' ;;
      antigravity) label=Antigravity;       token_glob='antigravity-*.json' ;;
      kimi)        label=Kimi;              token_glob='kimi-[0-9]*.json' ;;
      kimi-ai)     label=Kimi.ai;           token_glob='kimi-ai-*.json' ;;
      xai)         label=xAI;               token_glob='xai-*.json' ;;
      *) fail 'Unsupported subscription provider' ;;
    esac
    login_log=$provider-login.log
    # Keep the original Codex log path on upgrades.
    if [[ $provider == codex ]]; then login_log=login.log; fi
    ;;
  *) fail "Unknown subs operation: $action" ;;
esac
root=${TUSE_HOME:-$HOME/.tuse}/cpa
[[ $action != finish || -d $root ]] || exit 0
mkdir -p "$root"
cd "$root"
root=$(pwd -P)
chmod 700 .
bin=$root/bin/cliproxyapi
config=$root/config.yaml

lock() {
  if [[ $(uname -s) == Darwin ]]; then
    lockf -s -t "$2" "$1"
  else
    flock -x -w "$2" "$1"
  fi
}

install() {
  local version=8.1.8 system arch suffix= checksum asset work actual
  system=$(uname -s)
  arch=$(uname -m)
  case "$system/$arch" in
    Darwin/arm64)   system=darwin; arch=aarch64; checksum=ce345e8aca90dc76620fedeffd4eb1b6114d6d407474c52df4eff038ab9c34a6 ;;
    Darwin/x86_64)  system=darwin; arch=amd64; checksum=e03306c2017953cb7b02324aa458af180da1c8c8615f6c2c762d6dcf81be2137 ;;
    Linux/aarch64|Linux/arm64)
                    system=linux; arch=aarch64; suffix=_no-plugin; checksum=fc0dd172ac19de782aadfea04cae08cc3079e7127ca786990184f2f408ee88b5 ;;
    Linux/x86_64)   system=linux; arch=amd64; suffix=_no-plugin; checksum=4b43724a787d24f01fb09bde8e6b2374a42b167eb9a79208acd32b44977039b7 ;;
    *) fail "Unsupported CLIProxyAPI platform: $system/$arch" ;;
  esac
  asset=CLIProxyAPI_${version}_${system}_${arch}${suffix}.tar.gz
  mkdir -p bin
  work=$(mktemp -d bin/.setup.XXXXXXXX)
  (
    # Use the pinned upstream archive and extract only the executable.
    trap 'rm -rf -- "$work"' EXIT
    curl -qfsSL --proto '=https' --proto-redir '=https' --connect-timeout 10 --max-time 120 \
      -o "$work/archive" "https://github.com/router-for-me/CLIProxyAPI/releases/download/v$version/$asset"
    if command -v sha256sum >/dev/null; then
      actual=$(sha256sum < "$work/archive")
    else
      actual=$(shasum -a 256 < "$work/archive")
    fi
    [[ ${actual%% *} == "$checksum" ]] || fail 'CLIProxyAPI release checksum did not match'
    tar -xOzf "$work/archive" cli-proxy-api > "$work/cliproxyapi"
    chmod 700 "$work/cliproxyapi"
    mv -f "$work/cliproxyapi" "$bin"
  )
}

# PID + start time prevents stale registrations (and avoids signalling a reused PID).
started_at() {
  local state stamp
  read -r state stamp < <(ps -p "$1" -o stat= -o lstart=) || return 1
  [[ $state != Z* && -n $stamp ]] || return 1
  printf '%s\n' "$stamp"
}

clients_update() {
  local entry pid stamp
  mkdir -p clients
  for entry in clients/*; do
    [[ -f $entry ]] || continue
    pid=${entry##*/}
    if [[ ! $pid =~ ^[1-9][0-9]*$ ]] || ! stamp=$(started_at "$pid") || [[ $(cat "$entry") != "$stamp" ]]; then
      rm -f -- "$entry"
    fi
  done
  if [[ $action == finish ]]; then
    rm -f -- "clients/$client"
  else
    started_at "$client" > "clients/$client" || fail 'Could not identify the current Tuse process'
  fi
}

load_settings() {
  read -r port key < settings
  [[ $port =~ ^[1-9][0-9]{0,4}$ && $key =~ ^[a-f0-9]{64}$ ]] || fail 'Invalid CLIProxyAPI settings'
  base=http://127.0.0.1:$port/v1
}

check_port() {
  local peer
  peer=$(curl -qs --noproxy '*' --max-time 1 -o /dev/null -w '%{remote_ip}' \
    "http://127.0.0.1:$port/v1/models" || true)
  [[ -z $peer ]] || fail "CLIProxyAPI port $port is already in use"
}

configure() {
  local yaml_root
  if [[ ! -s settings ]]; then
    port=${SUBS_PORT:-28317}
    [[ $port =~ ^[1-9][0-9]{0,4}$ ]] && (( port <= 65535 )) || fail 'SUBS_PORT must be a valid TCP port'
    check_port
    key=$(openssl rand -hex 32)
    printf '%s %s\n' "$port" "$key" > settings.tmp
    mv -f settings.tmp settings
  fi
  load_settings
  mkdir -p auth
  printf 'Authorization: Bearer %s\n' "$key" > api-header.tmp
  mv -f api-header.tmp api-header
  if [[ ! -f $config ]]; then
    # Quote the absolute path for YAML, including apostrophes.
    [[ $root != *[[:cntrl:]]* ]] || fail 'Tuse home contains a control character'
    yaml_root="${root//\'/''}"
    cat > config.tmp <<EOF
config-version: 8
server:
  host: 127.0.0.1
  port: $port
  kv-store:
    disabled: true
management:
  allow-remote: false
  secret-key: ''
  disable-control-panel: true
access:
  api-keys: ['$key']
oauth:
  auth-dir: '$yaml_root/auth'
EOF
    mv -f config.tmp "$config"
  fi
}

# Do not inherit CLIProxyAPI env overrides (remote stores, management, etc.).
# Retain the environment needed for browser OAuth and outbound network access.
cpa() {
  local name vars=()
  for name in HOME PATH USER LOGNAME TMPDIR LANG DISPLAY WAYLAND_DISPLAY BROWSER \
    DBUS_SESSION_BUS_ADDRESS XDG_RUNTIME_DIR XDG_DATA_DIRS XAUTHORITY SSL_CERT_FILE SSL_CERT_DIR \
    HTTPS_PROXY HTTP_PROXY ALL_PROXY NO_PROXY https_proxy http_proxy all_proxy no_proxy; do
    [[ -z ${!name-} ]] || vars+=("$name=${!name}")
  done
  exec env -i "${vars[@]}" "$bin" -config "$config" "$@"
}
daemon_alive() {
  [[ -s daemon ]] && read -r pid stamp < daemon || return 1
  [[ $pid =~ ^[1-9][0-9]*$ && -n $stamp && $(started_at "$pid") == "$stamp" ]] || return 1
  [[ $(ps -ww -p "$pid" -o command=) == *"-config $config -local-model" ]] || return 1
}

stop() {
  local pid stamp signal i
  if daemon_alive; then
    for signal in TERM KILL; do
      kill -s "$signal" "$pid" 2>/dev/null || break
      for ((i=0; i<20; i++)); do
        daemon_alive || break 2
        sleep 0.1
      done
    done
    ! daemon_alive || fail 'Could not stop the managed CLIProxyAPI process'
  fi
  rm -f -- daemon
}

# Ignore any curl configuration/proxy and don't put the local API key in argv.
models() {
  curl -qfsS --noproxy '*' --max-time 1 -H @api-header "$base/models" 2>/dev/null
}

ensure() {
  local pid stamp deadline child
  if daemon_alive && models >/dev/null; then
    return
  fi
  stop
  check_port

  # Put the daemon in a different process group from Tuse's shell job, and
  # explicitly drop lock FDs and all of the shell job's streams.
  set -m
  ( trap '' HUP; cpa -local-model ) 8>&- 9>&- </dev/null > daemon.log 2>&1 &
  child=$!
  set +m
  if stamp=$(started_at "$child"); then
    printf '%s %s\n' "$child" "$stamp" > daemon
    deadline=$((SECONDS + 8))
    while ((SECONDS < deadline)); do
      kill -0 "$child" 2>/dev/null || break
      if models >/dev/null && daemon_alive; then
        return
      fi
      sleep 0.15
    done
  fi
  kill "$child" 2>/dev/null || true
  rm -f -- daemon
  fail "CLIProxyAPI did not start; see $root/daemon.log"
}

lifecycle() (
  lock 9 15 || fail 'Could not lock CLIProxyAPI state'
  clients_update
  if [[ $action == finish ]]; then
    local entries=(clients/*)
    if [[ ! -f ${entries[0]} ]]; then stop; fi
    return
  fi
  if [[ ! -x $bin ]]; then
    [[ $action == start ]] && return
    fail 'Run /login first'
  fi
  configure
  if [[ $action == logout ]]; then
    # Stop before deleting tokens so background refresh cannot write them back.
    stop
    rm -f -- auth/$token_glob "$login_log"
    case $provider in
      codex) rm -rf -- auth/.codex-refresh ;;
      antigravity) rm -f -- auth/antigravity.json ;;
    esac
  fi
  ensure
) 9>lifecycle.lock

account_command() (
  lock 8 0 || fail 'Another /subs command is already running'
  if [[ $action == setup && ! -x $bin ]]; then install; fi
  lifecycle
  load_settings
  if [[ $action == login ]]; then
    local i before response
    before=$(models || true)
    if ! ( cpa "-$provider-login" ) 8>&- </dev/null > "$login_log" 2>&1 ||
       ! grep -Fxq "$label authentication successful!" "$login_log"; then
      fail "$label sign-in failed; see $root/$login_log"
    fi
    # Wait for the watcher to publish changes, even if other providers already have models.
    for ((i=0; i<20; i++)); do
      response=$(models || true)
      [[ -z $response || $response == "$before" ]] || break
      sleep 0.25
    done
  fi
  printf '{"base":"%s","key":"%s"}\n' "$base" "$key"
) 8>account.lock

case $action in
  start|finish) lifecycle ;;
  setup|login|logout) account_command ;;
esac
