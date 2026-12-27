#!/bin/bash
# Installs a package in an Ubuntu 22.04 container that copies what is known of
# TOS 7: the app folder on a volume that is mounted late, /var/api as a link to
# a folder only root may write to, accounts that TOS makes after unpacking, and
# the group allusers. Then: use, stop, restart the machine, update, remove.
# Development only, never packed.   tools/tnas.sh dist/<app>_x86_64.deb [port/proto to try]
set -uo pipefail
deb=$(readlink -f "$1"); app=$(dpkg-deb -f "$deb" Package); box=tnas-$app-$$; bad=0
docker image inspect tnas-test >/dev/null 2>&1 || { echo "first run tools/tnas-image.sh"; exit 2; }
trap 'docker rm -f $box >/dev/null 2>&1' EXIT
box_run() { docker exec "$box" bash -c "$1"; }
ok() { if box_run "$2" >/tmp/$box.out 2>&1; then echo "  ok    $1"; else echo "  FAIL  $1"; tail -15 /tmp/$box.out; bad=1; fi; }
up() { for _ in $(seq 40); do box_run "systemctl is-system-running 2>/dev/null | grep -qE 'running|degraded'" && return; sleep .5; done; echo "container did not start"; exit 2; }
docker run -d --name "$box" --privileged --cgroupns=private --tmpfs /run --tmpfs /tmp -e APP="$app" tnas-test >/dev/null; up
ask="curl -sf --max-time 5 --unix-socket /var/api/$app.sock -H 'Cookie: TMSESSNAME=a; X-Csrf-Token=b' -H 'X-Csrf-Token: b'"
box_run "mkdir -p /Volume1/@apps/$app && ln -s /Volume1/@apps/$app /usr/local/$app"
docker cp -q "$deb" "$box:/root/app.deb"
echo "install"
ok "dpkg installs before the account exists" "dpkg -i /root/app.deb"
box_run "useradd -r -u 1500 -g allusers -s /usr/sbin/nologin $app; systemctl restart $app"; sleep 1.5
ok "service runs" "systemctl is-active $app"
ok "health answers through /var/api" "$ask http://x/health"
ok "data without sign-in is refused" "test \$(curl -s -o /dev/null -w '%{http_code}' --unix-socket /var/api/$app.sock http://x/v2/proxy/$app/api/any) = 401"
ok "page opens" "$ask http://x/$app/ | grep -qi '<html'"
ok "process is not root" "test \$(ps -o uid= -C ${app:0:15} | tr -d ' ' | head -1) = 1500"
ok "nothing written outside its folders" "! find / -xdev -newer /root/app.deb -user $app -not -path '/Volume1/@apps/$app/*' -not -path '/srv/volume/@apps/$app*' -not -path '/proc/*' 2>/dev/null | grep ."
[ -n "${2:-}" ] && ok "listens on $2" "ss -lntuH | grep -E '^${2#*/}' | grep -q ':${2%/*} '"
box_run "echo keep > /Volume1/@apps/$app/data/keepme; chown $app /Volume1/@apps/$app/data/keepme"
echo "restart of the machine"
docker restart -t 15 "$box" >/dev/null; up; sleep 5
ok "volume came back late" "journalctl -b -u tnas-mntdata | grep -q Finished"
ok "service runs again by itself" "systemctl is-active $app"
ok "health answers" "$ask http://x/health"
echo "update"
ok "same package again" "dpkg -i /root/app.deb"; sleep 1.5
ok "service runs" "systemctl is-active $app"
ok "data kept" "grep -q keep /Volume1/@apps/$app/data/keepme"
echo "remove"
ok "dpkg removes" "dpkg -r $app"
ok "nothing left" "! { find /usr/local /etc/systemd /var/api /Volume1/@apps -name '*$app*' -not -path '/Volume1/@apps/$app' -not -path '/usr/local/$app' 2>/dev/null; find /Volume1/@apps/$app -mindepth 1 2>/dev/null; } | grep ."
ok "service gone" "! systemctl cat $app"
box_run "journalctl -u $app -o cat | grep -E 'ERROR|panic|denied' | sort | uniq -c | head" | sed 's/^/  log   /'
[ $bad = 0 ] && echo "$app: all passed" || echo "$app: problems above"
exit $bad
