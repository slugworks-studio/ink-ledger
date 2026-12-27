#!/bin/bash
# Builds the container image that tools/tnas.sh uses. Development only.
set -e
d=$(mktemp -d); trap 'rm -r "$d"' EXIT
cat > "$d/tnas-mntdata.service" <<'U'
[Unit]
Description=Mounts the data volume, late as on a NAS
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -c 'sleep 3; mount --bind /srv/volume /Volume1'
[Install]
WantedBy=multi-user.target
U
cat > "$d/api-folder.service" <<'U'
[Service]
Type=oneshot
ExecStart=/bin/sh -c 'mkdir -p -m 755 /tmp/api'
[Install]
WantedBy=sysinit.target
U
cat > "$d/Dockerfile" <<'D'
FROM ubuntu:22.04
RUN apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -yq --no-install-recommends systemd systemd-sysv bzip2 curl iproute2 procps && apt-get clean
RUN groupadd allusers && mkdir -p /srv/volume/@apps /Volume1 && ln -s /tmp/api /var/api && systemctl mask systemd-networkd-wait-online.service systemd-resolved.service
COPY *.service /etc/systemd/system/
RUN systemctl enable tnas-mntdata.service api-folder.service
CMD ["/sbin/init"]
D
docker build -q --network host --build-arg http_proxy --build-arg https_proxy --build-arg HTTP_PROXY="$HTTP_PROXY" --build-arg HTTPS_PROXY="$HTTPS_PROXY" -t tnas-test "$d"
