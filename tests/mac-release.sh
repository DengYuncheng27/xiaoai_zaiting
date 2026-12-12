#!/bin/sh
# Exercise the real control flow in an empty installation with shell stubs.
# Never invoke SSH, Docker, curl, or a real home directory.
set -eu
script="$(pwd)/tools/mac-release.sh"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export HOME="$tmp"
mkdir -p "$HOME/Zaiting/src"
cd "$HOME/Zaiting/src"
touch compose.yaml .env
echo old > current
echo old > tagged
echo older > previous

shasum(){ echo 'checked  compose.yaml'; }
curl(){
 case "$*" in
  */api/health) echo '{"demo":false,"ok":true,"pairOnly":false}';;
  */api/state) if [ "${fail:-}" = setup ] && [ "$(cat current)" = new ]; then echo '{"setup":true}'; else echo '{"setup":false}'; fi;;
  *) return 1;;
 esac
}
docker(){
 case "$*" in
  'compose -p zaiting -f compose.yaml config -q') ;;
  'compose -p zaiting -f compose.yaml ps -q app') echo app;;
  'compose -p zaiting -f compose.yaml up -d --no-build --pull never --no-deps app')
    cat tagged > current; cat current >> changes
    if [ "${fail:-}" = start ] && [ "$(cat current)" = new ]; then return 1; fi;;
  'inspect --format {{.Image}} app') cat current;;
  'inspect --format {{range .Config.Cmd}}'*) printf '%s\n' -origin http://home.invalid;;
  'inspect --format {{range .Mounts}}'*) echo zaiting_private;;
  'image inspect --format {{.Id}} zaiting:home') cat tagged;;
  'image inspect --format {{.Id}} zaiting:git-rev') echo new;;
  'image inspect --format {{.Id}} zaiting:previous') cat previous;;
  'image inspect --format '*org.opencontainers.image.revision*) echo rev;;
  'image inspect --format '*zaiting.compose*) echo checked;;
  'image inspect --format '*zaiting.base*) echo "${parent:-old}";;
  'tag '*' zaiting:switch-from') ;;
  'tag '*' zaiting:previous') echo "$2" > previous;;
  'tag '*' zaiting:home') echo "$2" > tagged;;
  *) echo "Unexpected docker operation $*" >&2; return 1;;
 esac
}
release(){ (set -- "$1" rev none; . "$script"); }
reject(){
 if release "$1" >/dev/null 2>&1; then echo "Unexpected success: $1" >&2; exit 1; fi
 [ "$(cat current)" = old ] && [ "$(cat tagged)" = old ] && [ "$(cat previous)" = older ] || exit 1
}
release status
mkdir ../.release-lock
reject activate
rmdir ../.release-lock
parent=changed
reject activate
unset parent
[ ! -f changes ]
for fail in start setup; do
 reject activate
 [ "$(tail -2 changes | tr '\n' ' ')" = 'new old ' ]
done
unset fail
release activate
[ "$(cat current)" = new ]
[ "$(cat previous)" = old ]
release rollback
[ "$(cat current)" = old ]
[ "$(cat previous)" = new ]
[ ! -e ../.release-lock ]
echo 'OK: lock, concurrent release, failed start, failed health, activation and rollback'
