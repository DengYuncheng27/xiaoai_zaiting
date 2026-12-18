#!/bin/sh
# Sent over SSH by mac.mjs. Only activate and rollback touch the home service.
set -eu
export PATH="/opt/homebrew/bin:/usr/local/bin:/Applications/Docker.app/Contents/Resources/bin:$PATH"
umask 077
action=$1
revision=$2
checksum=$3
expected_base=${4:-}
sender_action=${5:-normal}
base="$HOME/Zaiting"
runtime="$base/miplay"
agent=local.zaiting.miplay
plist="$HOME/Library/LaunchAgents/$agent.plist"
cd "$base/src"
die() { echo "$*" >&2; exit 1; }
compose() { docker compose -p zaiting -f compose.yaml "$@"; }
container() { compose ps -q app; }
image() { docker inspect --format '{{.Image}}' "$(container)"; }
image_id() { docker image inspect --format '{{.Id}}' "$1"; }
label() { docker image inspect --format "{{index .Config.Labels \"$2\"}}" "$1"; }
hash_file() { shasum -a 256 "$1" | awk '{print $1}'; }
[ -f .env ] && [ -f compose.yaml ] || die 'Missing existing home installation'
compose config -q
old=$(image)
[ -n "$old" ] && [ "$old" = "$(image_id zaiting:home)" ] || die 'Home image is not the running image'
origin=$(docker inspect --format '{{range .Config.Cmd}}{{println .}}{{end}}' "$(container)" | awk '$0=="-origin" {getline;print;exit}')
case "$origin" in http://*|https://*) ;; *) die 'No origin in home command';; esac
health() { curl -fsS --noproxy '*' --max-time 4 "$1/api/health"; }
home_health=$(health "$origin")
case "$home_health" in *'"demo":false,"ok":true,"pairOnly":false'*) ;; *) die 'Expected healthy home service';; esac
[ "$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$(container)")" = zaiting_private ] || die 'Unexpected data volume'
echo "Home $old $(label "$old" org.opencontainers.image.revision)"
if [ "$action" = status ]; then
  # Read-only checks for the optional host-side MiPlay sender. No LAN
  # discovery, account reads or processes are started by this check.
  PATH="$HOME/.cargo/bin:$PATH"
  available() { if command -v "$1" >/dev/null 2>&1; then echo yes; else echo no; fi; }
  echo "MiPlay host: $(uname -m) ffmpeg=$(available ffmpeg) cargo=$(available cargo) sender-on-path=$(available zaiting-miplay)"
  if [ -f "$plist" ]; then
    if [ -x "$runtime/zaiting-miplay" ] && grep -Eq '^[a-f0-9]{40}$' "$runtime/revision"; then
      echo "MiPlay installed: $(head -1 "$runtime/revision")"
    fi
    if launchctl print "gui/$(id -u)/$agent" >/dev/null 2>&1; then
      echo 'MiPlay login agent: loaded'
    else
      echo 'MiPlay login agent: inactive'
    fi
  fi
  exit 0
fi
if [ "$action" = stage ] && [ -n "$expected_base" ]; then
  [ "$(label "$old" org.opencontainers.image.revision)" = "$expected_base" ] || die 'The running revision has changed. Check status and integrate the new version.'
fi
lock="$base/.release-lock"
mkdir "$lock" || die 'Another release has the lock'
tmp=
demo=
sender_pid=
new_runtime=
new_plist=
new_agent=
new_config=
updating=
restore=
start() {
 docker tag "$1" zaiting:home || return 1
 compose up -d --no-build --pull never --no-deps app || return 1
 for attempt in 1 2 3 4 5 6 7 8 9 10; do
  if [ "$(image)" = "$1" ] && [ "$(health "$origin")" = "$home_health" ]; then
   state=$(curl -fsS --noproxy '*' --max-time 4 "$origin/api/state") || return 1
   case "$state" in *'"setup":false'*) return 0;; esac
  fi
  sleep 1
 done
 return 1
}
cleanup(){
 result=$?
 trap - EXIT HUP INT TERM
 if [ -n "$updating" ]; then
  echo 'Restoring the previous MiPlay login agent.' >&2
  restore_sender || { echo "Check the MiPlay backup in $tmp" >&2; tmp=; }
 fi
 if [ -n "$restore" ]; then
  echo 'Activation failed. Restoring the original image.' >&2
  start "$restore" || echo "RESTORE FAILED. Last working image: $restore" >&2
 fi
 if [ -n "$demo" ]; then docker rm -f "$demo" >/dev/null 2>&1 || :; fi
 if [ -n "$sender_pid" ]; then stop_probe; fi
 if [ -n "$new_runtime" ]; then undo_sender || echo 'Check the partially installed MiPlay sender before retrying.' >&2; fi
 if [ -n "$tmp" ]; then rm -rf -- "$tmp"; fi
 rmdir "$lock"
 exit "$result"
}
stop_probe(){
  kill "$sender_pid" 2>/dev/null || :
  wait "$sender_pid" 2>/dev/null || :
  sender_pid=
}
check_sender(){
  sender="$tmp/extras/miplay/zaiting-miplay"
  [ "$(uname -m)" = arm64 ] || die 'This sender build needs an Apple Silicon Mac'
  chmod 700 "$sender" || die 'Cannot make staged sender executable'
  "$sender" --check || die 'Sender transcoding check failed'
  openssl rand -hex 32 > "$tmp/probe.key" || die 'Failed to create a temporary sender key'
  ZAITING_MIPLAY_PORT=0 ZAITING_MIPLAY_TOKEN="$(cat "$tmp/probe.key")" "$sender" > "$tmp/probe.port" &
  sender_pid=$!
  for attempt in 1 2 3 4 5; do
    if [ -s "$tmp/probe.port" ]; then break; fi
    sleep 1
  done
  port=$(cat "$tmp/probe.port")
  case "$port" in ''|*[!0-9]*) die 'Sender did not bind its temporary loopback port';; esac
  # Only discover receivers. No speakers are connected and no data volume
  # or host credentials are available to this read-only candidate container.
  for attempt in 1 2 3; do
    result=$(docker run --rm -i --read-only --cap-drop=ALL --security-opt=no-new-privileges \
      "$built" -check -miplay "http://host.docker.internal:$port" < "$tmp/probe.key") || die 'The candidate container could not reach the temporary sender'
    count=${result#MiPlay devices: }
    case "$count" in ''|*[!0-9]*) die 'Invalid sender discovery result';; esac
    echo "MiPlay devices: $count"
    if [ "$count" -ge 1 ]; then break; fi
    if [ "$attempt" != 3 ]; then sleep 1; fi
  done
  [ "$count" -ge 1 ] || die 'No MiPlay receivers found. Check the speakers and the host network before staging with MiPlay.'
  stop_probe
}
# The candidate, not the older running image, knows how to configure a new
# sender. This command accesses only speakers.json and miplay.json. No key
# value is placed in a command argument, the plist or container environment.
sender_config(){
  docker run --rm -i --read-only --cap-drop=ALL --security-opt=no-new-privileges \
    -v zaiting_private:/data "$next" -data /data -miplay-install -miplay "$1" < "$runtime/sender.key"
}
undo_sender(){
  if [ -n "$new_config" ]; then sender_config off || return 1; fi
  if [ -n "$new_agent" ]; then launchctl bootout "$domain/$agent" || return 1; fi
  if [ -n "$new_plist" ]; then rm -f -- "$plist" || return 1; fi
  rm -f -- "$runtime/agent.plist" "$runtime/sender.key" "$runtime/ready" "$runtime/sender.log" "$runtime/revision" "$runtime/zaiting-miplay" || return 1
  rmdir "$runtime"
}
verify_sender(){
  src="$base/miplay-staged/$revision/zaiting-miplay"
  [ -x "$src" ] || die 'Stage the MiPlay sender for this revision before activation'
  digest=$(label "$next" zaiting.miplay)
  [ -n "$digest" ] && [ "$digest" = "$(hash_file "$src")" ] || die 'Sender does not match the staged image'
  domain="gui/$(id -u)"
  launchctl print "$domain" >/dev/null 2>&1 || die 'Log in to the Mac desktop before installing the sender'
}
install_sender(){
  verify_sender
  if [ -e "$plist" ] || [ -L "$plist" ] || launchctl print "$domain/$agent" >/dev/null 2>&1; then
    die 'An existing MiPlay login agent was preserved'
  fi
  mkdir -p "$HOME/Library/LaunchAgents" || die 'Cannot access login agents'
  mkdir "$runtime" || die 'An existing MiPlay directory was preserved'
  new_runtime=yes
  cp "$src" "$runtime/zaiting-miplay" || die 'Cannot copy the sender'
  [ "$digest" = "$(hash_file "$runtime/zaiting-miplay")" ] || die 'Sender copy failed verification'
  echo "$revision" > "$runtime/revision" || die 'Cannot save the sender revision'
  openssl rand -hex 32 > "$runtime/sender.key" || die 'Cannot create the private sender key'
  p="$runtime/agent.plist"
  plutil -create xml1 "$p" &&
    plutil -insert Label -string "$agent" "$p" &&
    plutil -insert ProgramArguments -array "$p" &&
    plutil -insert ProgramArguments.0 -string "$runtime/zaiting-miplay" "$p" &&
    plutil -insert EnvironmentVariables -dictionary "$p" &&
    plutil -insert EnvironmentVariables.PATH -string '/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin' "$p" &&
    plutil -insert EnvironmentVariables.ZAITING_MIPLAY_TOKEN_FILE -string "$runtime/sender.key" "$p" &&
    plutil -insert EnvironmentVariables.ZAITING_MIPLAY_PORT -string 18563 "$p" &&
    plutil -insert StandardOutPath -string "$runtime/ready" "$p" &&
    plutil -insert StandardErrorPath -string "$runtime/sender.log" "$p" &&
    plutil -insert RunAtLoad -bool YES "$p" &&
    plutil -insert KeepAlive -bool YES "$p" &&
    plutil -lint "$p" >/dev/null || die 'Cannot create the MiPlay login agent'
  ln "$p" "$plist" || die 'Cannot install the MiPlay login agent'
  new_plist=yes
  rm -f -- "$p" || die 'Cannot finalize the MiPlay login agent'
  start_sender
  for attempt in 1 2 3; do
    if sender_config http://host.docker.internal:18563; then
      new_config=yes
      echo 'MiPlay login agent ready. Verified at least one bound receiver.'
      return 0
    fi
    if [ "$attempt" != 3 ]; then sleep 1; fi
  done
  die 'Could not safely configure MiPlay for a bound speaker'
}
start_sender(){
  : > "$runtime/ready" || die 'Cannot reset the sender readiness check'
  launchctl bootstrap "$domain" "$plist" || die 'Cannot load the MiPlay login agent'
  new_agent=yes
  for attempt in 1 2 3 4 5; do
    if [ -s "$runtime/ready" ]; then break; fi
    sleep 1
  done
  grep -qx 18563 "$runtime/ready" || die 'The MiPlay agent could not bind the local port'
  # macOS can ask for Local Network access on the first lookup by a login
  # agent. Keep the agent alive while the user responds. No address or ID
  # is copied out of the host. The key is passed via stdin, not argv.
  attempt=0
  while :; do
    code=$(printf 'Authorization: Bearer %s\n' "$(cat "$runtime/sender.key")" |
      curl -sS --noproxy '*' --max-time 7 --header @- -o /dev/null -w '%{http_code}' http://127.0.0.1:18563/v1/devices) || die 'Login agent stopped before the first lookup'
    case "$code" in
      200) echo 'MiPlay login agent discovery: OK'; break;;
      503)
        if [ "$attempt" = 0 ]; then
          grep -E '^MiPlay discovery OS error: [0-9]+$' "$runtime/sender.log" | tail -1 >&2
          echo 'Check Local Network access for zaiting-miplay on the Mac. Waiting up to three minutes.' >&2
        fi
        [ "$attempt" -lt 36 ] || die 'MiPlay local network lookup failed'
        attempt=$((attempt + 1))
        sleep 5;;
      *) die "MiPlay agent readiness check returned HTTP $code";;
    esac
  done
}
restore_sender(){
  if launchctl print "$domain/$agent" >/dev/null 2>&1; then
    launchctl bootout "$domain/$agent" || return 1
  fi
  mv -f "$tmp/original" "$runtime/zaiting-miplay" || return 1
  mv -f "$tmp/prior-revision" "$runtime/revision" || return 1
  : > "$runtime/ready" || return 1
  launchctl bootstrap "$domain" "$plist" || return 1
  for attempt in 1 2 3 4 5; do
    if grep -qx 18563 "$runtime/ready"; then return 0; fi
    sleep 1
  done
  return 1
}
update_sender(){
  verify_sender
  [ -f "$plist" ] && [ ! -L "$plist" ] && [ -s "$runtime/sender.key" ] &&
    [ -x "$runtime/zaiting-miplay" ] && [ -s "$runtime/revision" ] &&
    launchctl print "$domain/$agent" >/dev/null 2>&1 || die 'No running managed MiPlay login agent'
  prior=$(cat "$runtime/revision")
  case "$prior" in ''|*[!a-f0-9]*) die 'Unknown installed sender revision';; esac
  [ "${#prior}" = 40 ] && cmp -s "$runtime/zaiting-miplay" "$base/miplay-staged/$prior/zaiting-miplay" || die 'Existing sender was modified. Preserving it.'
  tmp=$(mktemp -d "$base/.sender.XXXXXXXX") || die 'Cannot create a sender backup'
  cp -p "$runtime/zaiting-miplay" "$tmp/original" &&
    cp "$runtime/revision" "$tmp/prior-revision" &&
    cp -p "$src" "$tmp/next" &&
    echo "$revision" > "$tmp/revision" &&
    [ "$digest" = "$(hash_file "$tmp/next")" ] || die 'Cannot verify the sender update'
  launchctl bootout "$domain/$agent" || die 'Could not stop the original login agent'
  updating=yes
  mv -f "$tmp/next" "$runtime/zaiting-miplay" &&
    mv -f "$tmp/revision" "$runtime/revision" || die 'Could not update the login agent'
  start_sender
  # Keep the original key, plist and settings. Validate the existing
  # binding in a read-only container before restarting the home app.
  for attempt in 1 2 3; do
    if docker run --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges \
      -v zaiting_private:/data:ro "$next" -data /data -check -miplay-install; then return 0; fi
    if [ "$attempt" != 3 ]; then sleep 1; fi
  done
  die 'The updated agent could not reach the bound speakers'
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
candidate="zaiting:git-$revision"
unchanged(){
 [ "$(image)" = "$old" ] && [ "$(image_id zaiting:home)" = "$old" ] || die 'Home changed during this run'
}
case "$action" in
 stage)
  tmp=$(mktemp -d "$base/.stage.XXXXXXXX")
  cat > "$tmp/package.tgz"
  [ "$(hash_file "$tmp/package.tgz")" = "$checksum" ] || die 'Upload checksum mismatch'
  tar -xzf "$tmp/package.tgz" -C "$tmp"
  cmp -s compose.yaml "$tmp/compose.yaml" || die 'Compose changed. Review the deployment configuration separately.'
  sender_hash=none
  if [ -f "$tmp/extras/miplay/zaiting-miplay" ]; then
    sender_hash=$(hash_file "$tmp/extras/miplay/zaiting-miplay")
    [ -n "$sender_hash" ] || die 'Could not verify sender hash'
  fi
  built=$(docker build -q --network none --label "org.opencontainers.image.revision=$revision" --label "zaiting.miplay=$sender_hash" \
   --label "zaiting.base=$old" --label "zaiting.compose=$(hash_file compose.yaml)" "$tmp")
  demo=$(docker run -d --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges \
   -p 127.0.0.1::18562 "$built" -mode demo -listen :18562)
  url="http://$(docker port "$demo" 18562/tcp)"
  for attempt in 1 2 3 4 5; do
   if health "$url" 2>/dev/null | grep -q '"demo":true,"ok":true'; then break; fi
   sleep 1
  done
  health "$url" | grep -q '"demo":true,"ok":true' || die 'Silent preview failed'
  curl -fsS --noproxy '*' --max-time 4 "$url/api/state" | grep -q '"id":"living"' || die 'Missing demo room'
  curl -fsS --noproxy '*' --max-time 4 "$url/app.js" >/dev/null
  if [ -f "$tmp/extras/miplay/zaiting-miplay" ]; then
    check_sender
    unchanged
    dest="$base/miplay-staged/$revision"
    mkdir -p "$base/miplay-staged"
    if [ -d "$dest" ]; then
      cmp -s "$dest/zaiting-miplay" "$sender" || die 'A different sender is already staged for this revision.'
    else
      mv "$tmp/extras/miplay" "$dest"
    fi
    echo "MiPlay staged for $revision. Temporary sender stopped."
  fi
  unchanged
  docker tag "$built" "$candidate"
  docker image prune -f >/dev/null 2>&1 || :
  echo "Ready $candidate. Home was not restarted."
  exit 0
  ;;
 activate)
  next=$(image_id "$candidate")
  [ "$(label "$next" org.opencontainers.image.revision)" = "$revision" ] || die 'Revision mismatch'
  [ "$next" != "$old" ] || { echo 'Already active'; exit 0; }
  [ "$(label "$next" zaiting.base)" = "$old" ] || die 'A different version was released. Integrate and stage again.'
  [ "$(label "$next" zaiting.compose)" = "$(hash_file compose.yaml)" ] || die 'Compose changed since staging'
  ;;
 rollback)
  next=$(image_id zaiting:previous)
  [ "$(label "$old" zaiting.base)" = "$next" ] || die 'No matching rollback for the running image'
  ;;
 *) die 'Unknown action';;
esac
unchanged
if [ "$action" = activate ] && [ "$sender_action" != normal ]; then
  case "$sender_action" in
    install) install_sender;;
    update) update_sender;;
    *) die 'Unknown sender action';;
  esac
  unchanged
fi
docker tag "$old" zaiting:switch-from
restore=$old
start "$next" || exit 1
if [ -n "$new_runtime" ] || [ -n "$updating" ]; then
  compose exec -T app /zaiting -data /data -check -miplay-install || die 'The new app could not reach a bound speaker'
fi
docker tag "$old" zaiting:previous
restore=
new_runtime=
updating=
echo "Running $next. Previous $old."
