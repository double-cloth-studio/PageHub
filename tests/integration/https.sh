#!/usr/bin/env bash
# 仅在无外网的临时容器内用测试 CA、模拟凭据和本机 HTTP 服务验证入口。
set -Eeuo pipefail
[[ -f /.dockerenv && ! -e /sys/class/net/eth0 && -d /etc/pagehub && -z "$(ls -A /etc/pagehub)" ]] || exit 1
export PAGEHUB_ROOT="$(mktemp -d)" PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org:63445
cd "$PAGEHUB_ROOT"
mkdir -p secrets config state/https
ln -s /etc/pagehub secrets/https
export XDG_DATA_HOME="$PAGEHUB_ROOT/state/https" XDG_CONFIG_HOME="$PAGEHUB_ROOT/state"
ln -s "$XDG_DATA_HOME" /data
export SSL_CERT_FILE="$PWD/root.crt"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout root.key -out root.crt \
  -subj /CN=TestRoot -days 90 2>/dev/null
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout test.key -out test.csr \
  -subj /CN=portal.example.org 2>/dev/null
echo subjectAltName=DNS:portal.example.org > extensions
openssl x509 -req -in test.csr -CA root.crt -CAkey root.key -CAcreateserial -days 30 -out test.crt -extfile extensions
cert() { /test/pagehub-runner cert "$@"; }
# 与签发测试共同运行，确保三家插件、凭据文件引用和端口均被真实 Caddy 接受。
for provider in alidns tencentcloud cloudflare auto; do
  id=mock-secret-id
  if [[ "$provider" == cloudflare ]]; then id=''; fi
  printf '%s\n%040d\n' "$id" 1234 | cert setup "$provider"
  cert render server starting
  /test/pagehub-caddy validate --config /etc/pagehub/active.json
done
PAGEHUB_PUBLIC_ORIGIN=https://192.0.2.17 cert render server starting
grep -q '"profile":"shortlived"' /etc/pagehub/active.json
/test/pagehub-caddy validate --config /etc/pagehub/active.json
if cert import test.crt root.key 2>/dev/null; then exit 1; fi
cert import test.crt test.key
cert render wsl starting
echo wsl > config/entrypoint
mkdir web
echo healthy > web/healthz
python3 -m http.server 8080 -b 127.0.0.1 -d web &
/test/pagehub-caddy run --config /etc/pagehub/active.json >caddy.log 2>&1 &
pid=$!
trap 'tail -12 caddy.log' ERR
probe() {
  curl --retry 5 --retry-all-errors --cacert root.crt --resolve portal.example.org:63445:127.0.0.1 \
    -fs "$PAGEHUB_PUBLIC_ORIGIN/healthz" | grep -x healthy
}
probe
cert check | grep '"verified": true'
if cert renew 2>/dev/null; then exit 1; fi
# 仅替换平台的 systemd 调度。使用实际 Runner、私有套接字和 Caddy 热换证书。
mkdir -p current/scripts
cat >current/scripts/entrypoint.sh <<'EOF'
set -eu
[[ "$1" == recover ]]
if grep -q cloudflare config/certificate.json; then exit 1; fi
/test/pagehub-runner cert render wsl running
EOF
openssl x509 -req -in test.csr -CA root.crt -CAkey root.key -days 20 -out next.crt -extfile extensions
cert import next.crt test.key
served_serial() {
  openssl s_client -connect 127.0.0.1:63445 -servername portal.example.org </dev/null 2>/dev/null |
    openssl x509 -noout -serial
}
[[ "$(served_serial)" == "$(openssl x509 -in next.crt -noout -serial)" ]]
if printf '\n%040d\n' 1234 | cert setup cloudflare 2>rollback.log; then exit 1; fi
grep -q '已恢复原入口' rollback.log
grep -q import config/certificate.json
[[ "$(served_serial)" == "$(openssl x509 -in next.crt -noout -serial)" ]]
cert render server running
probe
cert render wsl running
probe
# 提供一份已有的测试证书模拟迁机，严禁接触正式 CA 和生产 DNS。
kill -TERM "$pid"
wait "$pid"
echo local > config/entrypoint
dir=state/https/caddy/certificates/acme-v02.api.letsencrypt.org-directory/portal.example.org
mkdir -p "$dir"
cp test.crt "$dir/portal.example.org.crt"
cp test.key "$dir/portal.example.org.key"
echo '{"sans":["portal.example.org"]}' > "$dir/portal.example.org.json"
printf '\n%040d\n' 1234 | cert setup cloudflare
cert render wsl starting
echo wsl > config/entrypoint
/test/pagehub-caddy run --config /etc/pagehub/active.json >caddy.log 2>&1 &
pid=$!
probe
cert check > status.json
grep '"verified": true' status.json
grep '"can_renew": false' status.json
if grep -Eq 'warning|obtaining certificate' status.json || grep -q 'obtaining certificate' caddy.log; then exit 1; fi
[[ "$(curl -sS --unix-socket /data/pagehub.sock -o /dev/null -w '%{http_code}' http://localhost/pagehub/renew)" == 204 ]]
kill -TERM "$pid"
wait "$pid"
echo 'HTTPS 非标准端口、导入、可信链、双向热加载和复用测试通过'

# 用 Caddy 内置的测试 CA 和容器回环完成真实 HTTP-01，测试实例独立于被测入口。
echo "127.0.0.1 portal.example.org tls.example.org" >> /etc/hosts
cat > Caddyfile <<'EOF'
{
  admin off
  skip_install_trust
  auto_https disable_redirects
}
https://127.0.0.1:14000 {
  tls internal
  acme_server {
    challenges http-01 tls-alpn-01
    lifetime 12h
  }
}
EOF
XDG_DATA_HOME="$PWD/ca" /test/pagehub-caddy run --config Caddyfile >ca.log 2>&1 &
ca=$!
trap 'tail -12 ca.log; tail -16 caddy.log' ERR
curl -ksSf --retry 5 --retry-all-errors https://127.0.0.1:14000/acme/local/directory >/dev/null
export SSL_CERT_FILE="$PWD/ca/caddy/pki/authorities/local/root.crt"
echo local > config/entrypoint
cert setup auto
cert render server starting
echo server > config/entrypoint
python3 - <<'PY'
import json
config = json.load(open("/etc/pagehub/active.json"))
issuer = config["apps"]["tls"]["automation"]["policies"][0]["issuers"][0]
issuer["challenges"] = {"tls-alpn":{"disabled":True}}
issuer["ca"] = issuer["test_ca"] = "https://127.0.0.1:14000/acme/local/directory"
json.dump(config, open("acme.json", "w"))
PY
/test/pagehub-caddy run --config acme.json >caddy.log 2>&1 &
pid=$!
for attempt in {1..14}; do
  if cert check > status.json 2>/dev/null; then break; fi
  sleep 1
done
grep '"verified": true' status.json
grep 'certificate obtained successfully' caddy.log >/dev/null
# 仅改变测试 CA 的续期窗口，复用同一个实例、账户和证书缓存。
python3 - <<'PY'
import json
config = json.load(open("acme.json"))
config["apps"]["tls"]["automation"]["policies"][0]["renewal_window_ratio"] = 0.99999
json.dump(config, open("due.json", "w"))
PY
curl -fsS --unix-socket /data/pagehub.sock http://localhost/load -H 'Content-Type: application/json' -d @due.json
cert check | grep '"can_renew": true'
cert renew
grep 'certificate renewed successfully' caddy.log >/dev/null
cert events < caddy.log
cert check | grep '证书续期成功'
# 重启命中续期窗口，验证原生后台续期，不调用手动命令。
kill -TERM "$pid"
wait "$pid"
/test/pagehub-caddy run --config due.json >caddy.log 2>&1 &
pid=$!
for attempt in {1..15}; do
  if grep -q 'certificate renewed successfully' caddy.log; then break; fi
  sleep 1
done
grep -q 'certificate renewed successfully' caddy.log
sleep 1
cert check > before.json
kill -TERM "$ca"
wait "$ca"
if cert renew 2>/dev/null; then exit 1; fi
cert check > after.json
diff <(grep fingerprint before.json) <(grep fingerprint after.json)
cert events < caddy.log
cert check | grep '续期失败'
kill -TERM "$pid"
wait "$pid"
# 标准端口只允许 TLS-ALPN-01，确保自定义入口沿用 Caddy 的挑战处理。
XDG_DATA_HOME="$PWD/ca" /test/pagehub-caddy run --config Caddyfile >ca.log 2>&1 &
ca=$!
export PAGEHUB_PUBLIC_ORIGIN=https://tls.example.org
cert render server starting
python3 - <<'PY'
import json
config = json.load(open("/etc/pagehub/active.json"))
issuer = config["apps"]["tls"]["automation"]["policies"][0]["issuers"][0]
issuer["ca"] = issuer["test_ca"] = "https://127.0.0.1:14000/acme/local/directory"
issuer["challenges"] = {"http":{"disabled": True}}
json.dump(config, open("alpn.json","w"))
PY
curl -ksSf --retry 5 --retry-all-errors https://127.0.0.1:14000/acme/local/directory >/dev/null
/test/pagehub-caddy run --config alpn.json >caddy.log 2>&1 &
pid=$!
for attempt in {1..14}; do
  if cert check > status.json 2>/dev/null; then break; fi
  sleep 1
done
grep '"verified": true' status.json
grep -q 'tls-alpn-01' caddy.log
kill -TERM "$pid" "$ca"
wait "$pid"
echo '隔离 ACME 双挑战、签发、续期、故障保留及自动加载通过'
