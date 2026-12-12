#!/bin/sh
# Sent over SSH by mac.mjs. Only activate and rollback touch the home service.
set -eu
export PATH="/opt/homebrew/bin:/usr/local/bin:/Applications/Docker.app/Contents/Resources/bin:$PATH"
umask 077
action=$1
revision=$2
checksum=$3
base="$HOME/Zaiting"
cd "$base/src"
die() { echo "$*" >&2; exit 1; }
compose() { docker compose -p zaiting -f compose.yaml "$@"; }
container() { compose ps -q app; }
image() { docker inspect --format '{{.Image}}' "$(container)"; }
id() { docker image inspect --format '{{.Id}}' "$1"; }
label() { docker image inspect --format "{{index .Config.Labels \"$2\"}}" "$1"; }
hash_file() { shasum -a 256 "$1" | awk '{print $1}'; }
[ -f .env ] && [ -f compose.yaml ] || die 'Missing existing home installation'
compose config -q
old=$(image)
[ -n "$old" ] && [ "$old" = "$(id zaiting:home)" ] || die 'Home image is not the running image'
origin=$(docker inspect --format '{{range .Config.Cmd}}{{println .}}{{end}}' "$(container)" | awk '$0=="-origin" {getline;print;exit}')
case "$origin" in http://*|https://*) ;; *) die 'No origin in home command';; esac
health() { curl -fsS --noproxy '*' --max-time 4 "$1/api/health"; }
home_health=$(health "$origin")
case "$home_health" in *'"demo":false,"ok":true,"pairOnly":false'*) ;; *) die 'Expected healthy home service';; esac
[ "$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$(container)")" = zaiting_private ] || die 'Unexpected data volume'
echo "Home $old $(label "$old" org.opencontainers.image.revision)"
[ "$action" != status ] || exit 0
lock="$base/.release-lock"
mkdir "$lock" || die 'Another release has the lock'
tmp=
demo=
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
 if [ -n "$restore" ]; then
  echo 'Activation failed. Restoring the original image.' >&2
  start "$restore" || echo "RESTORE FAILED. Last working image: $restore" >&2
 fi
 if [ -n "$demo" ]; then docker rm -f "$demo" >/dev/null 2>&1 || :; fi
 if [ -n "$tmp" ]; then rm -rf -- "$tmp"; fi
 rmdir "$lock"
 exit "$result"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
candidate="zaiting:git-$revision"
unchanged(){
 [ "$(image)" = "$old" ] && [ "$(id zaiting:home)" = "$old" ] || die 'Home changed during this run'
}
case "$action" in
 stage)
  tmp=$(mktemp -d "$base/.stage.XXXXXXXX")
  cat > "$tmp/package.tgz"
  [ "$(hash_file "$tmp/package.tgz")" = "$checksum" ] || die 'Upload checksum mismatch'
  tar -xzf "$tmp/package.tgz" -C "$tmp"
  cmp -s compose.yaml "$tmp/compose.yaml" || die 'Compose changed. Review the deployment configuration separately.'
  built=$(docker build -q --network none --label "org.opencontainers.image.revision=$revision" \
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
  unchanged
  docker tag "$built" "$candidate"
  echo "Ready $candidate. Home was not restarted."
  exit 0
  ;;
 activate)
  next=$(id "$candidate")
  [ "$(label "$next" org.opencontainers.image.revision)" = "$revision" ] || die 'Revision mismatch'
  [ "$next" != "$old" ] || { echo 'Already active'; exit 0; }
  [ "$(label "$next" zaiting.base)" = "$old" ] || die 'A different version was released. Integrate and stage again.'
  [ "$(label "$next" zaiting.compose)" = "$(hash_file compose.yaml)" ] || die 'Compose changed since staging'
  ;;
 rollback)
  next=$(id zaiting:previous)
  [ "$(label "$old" zaiting.base)" = "$next" ] || die 'No matching rollback for the running image'
  ;;
 *) die 'Unknown action';;
esac
unchanged
docker tag "$old" zaiting:switch-from
restore=$old
start "$next" || exit 1
docker tag "$old" zaiting:previous
restore=
echo "Running $next. Previous $old."
