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
uname(){ echo arm64; }
id(){ echo 501; }
if ! command -v ln >/dev/null 2>&1; then
 ln(){ [ ! -e "$2" ] && cp "$1" "$2"; }
fi
plutil(){
 case "$1" in
  -create) touch "$3";;
  -insert) echo "$*" >> "$p";;
  -lint) grep -q ZAITING_MIPLAY_TOKEN_FILE "$2" && ! grep -q '0000000000000000' "$2";;
  *) return 1;;
 esac
}
launchctl(){
 case "$*" in
  'print gui/501') [ "${fail:-}" != loggedout ];;
  'print gui/501/local.zaiting.miplay') [ -f agentloaded ];;
  'bootstrap gui/501 '*)
    [ -f "$3" ] && [ -s "$runtime/sender.key" ] && [ "${fail:-}" != bootstrap ] || return 1
    if [ "${fail:-}" = updateboot ] && [ "$(cat "$runtime/revision")" = rev ]; then return 1; fi
    touch agentloaded
    echo 18563 > "$runtime/ready";;
  'bootout gui/501/local.zaiting.miplay') rm -f agentloaded;;
  *) return 1;;
 esac
}
if ! command -v chmod >/dev/null 2>&1; then
 # Minimal Git for Windows recognizes the #! line but has no chmod.
 chmod(){ [ "$1" = 700 ] && [ -f "$2" ]; }
fi
if ! command -v sleep >/dev/null 2>&1; then
 sleep(){ node -e 'setTimeout(()=>{},100)'; }
fi
openssl(){ printf '%064d\n' 0; }
tar(){
 [ "$1" = -xzf ] && [ "$3" = -C ] || return 1
 cp compose.yaml "$4/compose.yaml"
 [ "${with_sender:-}" = yes ] || return 0
 mkdir -p "$4/extras/miplay"
 cat > "$4/extras/miplay/zaiting-miplay" <<'END'
#!/bin/sh
set -eu
if [ "${1:-}" = --check ]; then exit 0; fi
[ "$ZAITING_MIPLAY_PORT" = 0 ] && [ "${#ZAITING_MIPLAY_TOKEN}" = 64 ] || exit 1
echo 39017
if command -v sleep >/dev/null 2>&1; then exec sleep 20; fi
END
}
curl(){
 case "$*" in
  *'http://127.0.0.1:18563/v1/devices')
    read -r header
    [ "$header" = "Authorization: Bearer $(cat "$runtime/sender.key")" ] || return 1
    if [ "${fail:-}" = key ]; then echo 403
    elif [ ! -f first_discovery ]; then touch first_discovery; echo 'MiPlay discovery OS error: 65' > "$runtime/sender.log"; echo 503
    else echo 200; fi;;
  */demo/api/health) echo '{"demo":true,"ok":true}';;
  */demo/api/state) echo '{"id":"living"}';;
  */demo/app.js) echo 'ok';;
  */api/health) echo '{"demo":false,"ok":true,"pairOnly":false}';;
  */api/state) if [ "${fail:-}" = setup ] && [ "$(cat current)" = new ]; then echo '{"setup":true}'; else echo '{"setup":false}'; fi;;
  *) return 1;;
 esac
}
docker(){
 case "$*" in
  'compose -p zaiting -f compose.yaml config -q') ;;
  'compose -p zaiting -f compose.yaml ps -q app') echo app;;
  'run --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges -v zaiting_private:/data:ro new -data /data -check -miplay-install')
    [ -f agentloaded ] && [ -f configured ] && [ "$(cat current)" = old ] && [ "${fail:-}" != precheck ] || return 1
    touch checked_update;;
  'compose -p zaiting -f compose.yaml exec -T app /zaiting -data /data -check -miplay-install')
    [ -f agentloaded ] && [ -f configured ] && [ "$(cat current)" = new ] && [ "${fail:-}" != postcheck ] || return 1
    touch verified;;
  'run --rm -i --read-only --cap-drop=ALL --security-opt=no-new-privileges -v zaiting_private:/data new -data /data -miplay-install -miplay '*)
    read -r key
    [ "${#key}" -eq 64 ] && [ -f agentloaded ] || return 1
    case "$*" in
      *' -miplay off') [ -f configured ] && rm -f configured;;
      *' -miplay http://host.docker.internal:18563')
        [ ! -e configured ] && [ "${fail:-}" != unbound ] && [ "$(cat current)" = old ] || return 1
        touch configured;;
      *) return 1;;
    esac;;
  'build -q --network none '*) echo built;;
  'run -d --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges -p 127.0.0.1::18562 built -mode demo -listen :18562') echo isolated;;
  'port isolated 18562/tcp') echo 127.0.0.1:39016/demo;;
  'run --rm -i --read-only --cap-drop=ALL --security-opt=no-new-privileges built -check -miplay http://host.docker.internal:39017')
    read -r key
    [ "${#key}" -eq 64 ] && [ "${fail:-}" != discovery ] || return 1
    if [ "${fail:-}" = empty ]; then echo 'MiPlay devices: 0'
    elif [ "${fail:-}" = single ]; then echo 'MiPlay devices: 1'
    elif [ ! -f discovered ]; then touch discovered; echo 'MiPlay devices: 0'
    else echo 'MiPlay devices: 2'; fi;;
  'rm -f isolated') touch stopped;;
  'tag built zaiting:git-rev') touch staged;;
  'image prune -f') touch pruned;;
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
  'image inspect --format '*zaiting.miplay*) if [ "${fail:-}" = hash ]; then echo mismatch; else echo checked; fi;;
  'image inspect --format '*zaiting.base*) echo "${parent:-old}";;
  'tag '*' zaiting:switch-from') ;;
  'tag '*' zaiting:previous') echo "$2" > previous;;
  'tag '*' zaiting:home') echo "$2" > tagged;;
  *) echo "Unexpected docker operation $*" >&2; return 1;;
 esac
}
release(){ (set -- "$1" rev none '' "${install_mode:-normal}"; . "$script"); }
reject(){
 if release "$1" >/dev/null 2>&1; then echo "Unexpected success: $1" >&2; exit 1; fi
 [ "$(cat current)" = old ] && [ "$(cat tagged)" = old ] && [ "$(cat previous)" = older ] || exit 1
}
release status
stage(){ (set -- stage rev checked "$1"; . "$script") </dev/null; }
if stage outdated >/dev/null 2>&1; then exit 1; fi
[ ! -f staged ]
with_sender=yes
fail=discovery
if stage rev >/dev/null 2>&1; then exit 1; fi
fail=empty
if stage rev >/dev/null 2>&1; then exit 1; fi
unset fail
[ ! -f staged ] && [ ! -e ../miplay-staged/rev ] && [ -f stopped ] || exit 1
fail=single
stage rev
unset fail
stage rev
[ -x ../miplay-staged/rev/zaiting-miplay ] && [ -f discovered ] && [ -f staged ] && [ -f pruned ] || exit 1
[ ! -e ../miplay-staged/rev/probe.key ] && [ ! -f changes ] && [ ! -e ../.release-lock ] || exit 1
unset with_sender
stage rev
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
install_mode=install
for fail in loggedout hash bootstrap key unbound start postcheck; do
 reject activate
 [ ! -e ../miplay ] && [ ! -e "$HOME/Library/LaunchAgents/local.zaiting.miplay.plist" ] || exit 1
 [ ! -e configured ] && [ ! -e agentloaded ] && [ ! -e ../.release-lock ] || exit 1
done
unset fail
mkdir ../miplay
touch ../miplay/preserved
reject activate
[ -f ../miplay/preserved ]
rm -f ../miplay/preserved
rmdir ../miplay
unset install_mode
release activate
[ "$(cat current)" = new ]
[ "$(cat previous)" = old ]
[ ! -e configured ] && [ ! -e agentloaded ] || exit 1
release rollback
[ "$(cat current)" = old ]
[ "$(cat previous)" = new ]
[ ! -e ../.release-lock ]
install_mode=install
release activate
[ "$(cat current)" = new ] && [ -f configured ] && [ -f agentloaded ] && [ -f verified ] || exit 1
[ -s ../miplay/sender.key ] && [ -f "$HOME/Library/LaunchAgents/local.zaiting.miplay.plist" ] || exit 1
release rollback
echo older > previous
oldrev=1111111111111111111111111111111111111111
echo "$oldrev" > ../miplay/revision
mkdir -p "../miplay-staged/$oldrev"
echo '# Previous sender' >> ../miplay/zaiting-miplay
cp ../miplay/zaiting-miplay "../miplay-staged/$oldrev/zaiting-miplay"
cp ../miplay/sender.key original.key
cp "$HOME/Library/LaunchAgents/local.zaiting.miplay.plist" original.plist
install_mode=update
for fail in hash updateboot key precheck start postcheck; do
 reject activate
 [ -f agentloaded ] && [ -f configured ] && [ ! -e ../.release-lock ] || exit 1
 [ "$(cat ../miplay/revision)" = "$oldrev" ]
 cmp -s "../miplay-staged/$oldrev/zaiting-miplay" ../miplay/zaiting-miplay
 cmp -s original.key ../miplay/sender.key
 cmp -s original.plist "$HOME/Library/LaunchAgents/local.zaiting.miplay.plist"
done
unset fail
rm -f checked_update verified
release activate
[ "$(cat current)" = new ] && [ -f configured ] && [ -f agentloaded ] && [ -f checked_update ] && [ -f verified ] || exit 1
cmp -s ../miplay-staged/rev/zaiting-miplay ../miplay/zaiting-miplay
cmp -s original.key ../miplay/sender.key
cmp -s original.plist "$HOME/Library/LaunchAgents/local.zaiting.miplay.plist"
[ "$(cat ../miplay/revision)" = rev ]
echo 'OK: isolated stage, lock, concurrent release, failed start, health, rollback, opt-in sender setup, update and recovery'
