#!/bin/bash
# Runs the tests that need other people's software. Development only.
#   tools/real.sh <file.pdf>
# Ubuntu: apt install cups-ipp-utils avahi-daemon snmpd   Python: pip install snmpsim
# ippeveprinter wants a running avahi-daemon and a machine with IPv6.
set -e
page=$(readlink -f "$1"); here=$(cd "$(dirname "$0")/.." && pwd); d=$(mktemp -d); chmod 755 "$d"
trap 'kill $(jobs -p) 2>/dev/null; rm -rf "$d"' EXIT
export INK_DIR=$d; cp "$page" "$d/page.pdf"; mkdir "$d/keys" "$d/cache" "$d/walks"; chmod 777 "$d/cache"; cp "$here"/testdata/*.snmprec "$d/walks"
openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=localhost -keyout "$d/keys/localhost.key" -out "$d/keys/localhost.crt" 2>/dev/null
ippeveprinter -p 8631 -M Acme -m "Jet 9" -n localhost -K "$d/keys" -f application/pdf,image/pwg-raster -c "$here/tools/engine.sh" "Acme Jet" >"$d/ipp.log" 2>&1 &
snmpsim-command-responder-lite --data-dir="$d/walks" --cache-dir="$d/cache" --agent-udpv4-endpoint=127.0.0.1:1161 ${SIM_USER:+--process-user=$SIM_USER --process-group=$SIM_USER} >"$d/sim.log" 2>&1 &
echo 'rocommunity public 127.0.0.1' > "$d/plain.conf"
{ cat "$d/plain.conf"; sed 's/^/override /' <<'T'
.1.3.6.1.2.1.43.5.1.1.17.1 octet_str "SN1"
.1.3.6.1.2.1.43.10.2.1.3.1.1 integer 7
.1.3.6.1.2.1.43.10.2.1.4.1.1 counter 3123456789
.1.3.6.1.2.1.43.11.1.1.4.1.1 integer 3
.1.3.6.1.2.1.43.11.1.1.4.1.2 integer 3
.1.3.6.1.2.1.43.11.1.1.5.1.1 integer 21
.1.3.6.1.2.1.43.11.1.1.5.1.2 integer 9
.1.3.6.1.2.1.43.11.1.1.6.1.1 octet_str "Black Toner"
.1.3.6.1.2.1.43.11.1.1.6.1.2 octet_str "Black Drum"
.1.3.6.1.2.1.43.11.1.1.7.1.1 integer 7
.1.3.6.1.2.1.43.11.1.1.8.1.1 integer 8000
.1.3.6.1.2.1.43.11.1.1.9.1.1 integer 7400
.1.3.6.1.2.1.43.11.1.1.9.1.2 integer -3
T
} > "$d/printer.conf"
snmpd -f -Lf "$d/1.log" -C -c "$d/plain.conf" -p "$d/1.pid" udp:127.0.0.1:2161 &
snmpd -f -Lf "$d/2.log" -C -c "$d/printer.conf" -p "$d/2.pid" udp:127.0.0.1:2162 &
sleep 4; cd "$here"
INK_IPP=localhost:8631 INK_SNMP=127.0.0.1:1161 INK_SNMPD=127.0.0.1:2161 INK_SNMPD_PRINTER=127.0.0.1:2162 go test -count=1 -run Live -v .
