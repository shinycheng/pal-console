#!/bin/sh
# Standalone smoke tests. No NAS paths, existing containers, user data or network.
# The official Linux amd64 image must already be available locally.
set -eu
cd "$(dirname "$0")/.."
image="${PAL_TEST_IMAGE:-ghcr.io/pocketpairjp/palserver:v1.1.1.106792}"
docker image inspect "$image" >/dev/null
d=$(mktemp -d)
tag=guard-$(basename "$d" | tr 'A-Z.' 'a-z-')
export tag
cleanup(){
 for m in lost transient stalled crash loop slow;do
    c="$tag-$m"
    if [ "$(docker inspect -f '{{index .Config.Labels "pc.guard.test"}}' "$c" 2>/dev/null || true)" = "$tag" ];then
      docker rm -f "$c" >/dev/null
    fi
 done
 rm -f "$d/fixture" "$d/pal-guard"
 rmdir "$d"
}
trap cleanup EXIT
trap 'exit 1' INT TERM
if [ -n "${PAL_TEST_GUARD:-}" ] && [ -n "${PAL_TEST_FIXTURE:-}" ];then
 cp "$PAL_TEST_GUARD" "$d/pal-guard"
 cp "$PAL_TEST_FIXTURE" "$d/fixture"
else
 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$d/pal-guard" ./cmd/pal-guard
 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$d/fixture" ./tests/guard-fixture
fi
chmod 0755 "$d/pal-guard" "$d/fixture"
for m in lost transient stalled crash loop slow; do
 docker run -d --name "$tag-$m" --network none --label "pc.guard.test=$tag" --user 999:999 --init --read-only --memory 96m --cap-drop ALL --security-opt no-new-privileges:true \
 --tmpfs /tmp:rw,nosuid,noexec,size=4m,uid=999,gid=999,mode=0700 --tmpfs /pal/Package/Pal/Saved:rw,nosuid,noexec,size=4m,uid=999,gid=999,mode=0700 \
 -v "$d/pal-guard:/guard:ro" -v "$d/fixture:/run/guard-fixture:ro" -v "$d/fixture:/pal/Package/Pal/Binaries/Linux/PalServer-Linux-Shipping:ro" -v "$d/fixture:/pal/Package/Pal/Binaries/Linux/steamclient.so:ro" \
 --tmpfs /run/pal-owner:rw,noexec,nosuid,size=1m,uid=999,gid=999,mode=0750 -e PAL_GUARD_SOCKET=/run/pal-owner/guard.sock -e "SCENARIO=$m" --entrypoint /bin/sh "$image" -ec '/run/guard-fixture seed; exec /guard' >/dev/null
done

echo "Running six scenarios with real 30-second probes"
for i in $(seq 1 65);do
 if docker logs "$tag-stalled" 2>&1 | grep -q 'event=save-recovered';then break;fi
 sleep 5
done
python3 -B - <<'PY'
import subprocess as sp,json,os
for name,count in [('lost',2),('crash',2),('transient',1),('stalled',1),('loop',3),('slow',1)]:
    cid=os.environ['tag']+'-'+name
    events=sp.check_output(['docker','logs',cid],stderr=sp.STDOUT).decode()
    assert events.count('TEST running process')==count and 'UNSAFE WRITE' not in events
    if name=='lost':assert 'world-unloaded-no-save' in events and 'TEST explicit save' not in events
    if name=='loop':assert 'restart-circuit-open' in events
    if name=='stalled':assert events.count('TEST explicit save')==1 and 'save-recovered' in events
    if name=='transient':assert 'state=incomplete' in events
    healthy=sp.run(['docker','exec',cid,'/guard','--health'],capture_output=True).returncode==0
    assert healthy==(name!='loop')
    print('Verified',name,'process starts',count,'health',healthy,'no unsafe save')
PY
if docker exec "$tag-slow" /guard 2>&1 | grep -q "another supervisor";then
 echo "Second supervisor refused"
else
 echo "Missing game directory lock" >&2;exit 1
fi
docker stop -t 70 "$tag-slow" >/dev/null
docker logs "$tag-slow" 2>&1 | grep -q 'TEST slow commit finished'
docker stop -t 40 "$tag-lost" "$tag-stalled" "$tag-crash" "$tag-transient" "$tag-loop" >/dev/null
for m in lost transient stalled crash slow;do
 docker logs "$tag-$m" 2>&1 | grep -q 'TEST shutdown'
 ! docker logs "$tag-$m" 2>&1 | grep -q 'UNSAFE WRITE'
done
