#!/bin/sh
# Run from this checkout on a Linux Docker host. Uses no production endpoint.
set -eu
cd "$(dirname "$0")/.."
case "$(uname -s)" in Linux) ;; *) echo "Requires a local Linux Docker daemon and bridge" >&2; exit 2;; esac
image=pal-console:0.4.0-rc.2
docker image inspect "$image" >/dev/null
tmp=$(mktemp -d)
label=pc-qa-$(basename "$tmp" | tr '.' '-')
panel="$label-panel"
mock="$label-fixture"
cleanup(){
 for name in "$panel" "$mock";do
  if [ "$(docker inspect -f '{{index .Config.Labels "pc.test"}}' "$name" 2>/dev/null || true)" = "$label" ]; then
   docker rm -f "$name" >/dev/null
  fi
 done
 if [ "$(docker network inspect -f '{{index .Labels "pc.test"}}' "$label" 2>/dev/null || true)" = "$label" ]; then
  docker network rm "$label" >/dev/null
 fi
 rm -f "$tmp/fixture"
 rmdir "$tmp"
}
trap cleanup EXIT
trap 'exit 1' INT TERM
if [ -n "${PC_TEST_FIXTURE:-}" ];then
 cp "$PC_TEST_FIXTURE" "$tmp/fixture"
else
 CGO_ENABLED=0 go build -trimpath -o "$tmp/fixture" ./tests/upstream-fixture
fi
chmod 0755 "$tmp/fixture"
set -- --internal
if [ -n "${PC_TEST_SUBNET:-}" ];then set -- "$@" --subnet "$PC_TEST_SUBNET";fi
docker network create "$@" --label "pc.test=$label" "$label" >/dev/null
docker run -d --name "$mock" --label "pc.test=$label" --network "$label" --network-alias pc-contract-server \
  --read-only --cap-drop ALL --security-opt no-new-privileges:true \
  --entrypoint /fixture -v "$tmp/fixture:/fixture:ro" "$image" >/dev/null
docker run -d --name "$panel" --label "pc.test=$label" --network "$label" \
  --read-only --tmpfs /data:rw,noexec,uid=10001,gid=10001,mode=0755 --cap-drop ALL \
  --security-opt no-new-privileges:true -e PUBLIC_BASE_URL=http://contract.invalid:8080 \
  -e ALLOW_PUBLIC_HTTP=true "$image" >/dev/null
target=$(docker inspect "$panel" -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}')
for i in 1 2 3 4 5; do
 if docker exec "$panel" /pal-console health 2>/dev/null; then break; fi
 sleep 1
done
docker exec "$panel" /pal-console claim | python3 -u tests/adapter_check.py "$target"
total=$(docker logs "$mock" 2>&1 | grep -c '^One simulated write 200$')
echo "Expected 24 upstream writes for 48 confirmations, observed $total"
test "$total" = 24
