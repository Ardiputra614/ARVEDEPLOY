#!/usr/bin/env bash
# End-to-end isolation test for the real build and runtime helpers under
# systemd. Run as root (via sudo) on a disposable machine with systemd as PID 1,
# such as a GitHub Actions Ubuntu runner. It installs nothing permanently
# outside /var/lib/arvedeploy, /var/cache/arvedeploy and /etc/arvedeploy.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
BUILD="sh ${REPO_ROOT}/scripts/arvedeploy-build"
RUNTIME="sh ${REPO_ROOT}/scripts/arvedeploy-runtime"
SHA_A=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
SHA_B=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
BUILDS=/var/lib/arvedeploy/builds
RELEASES=/var/lib/arvedeploy/releases

fail() { echo "FAIL: $*" >&2; exit 1; }
[[ "$(id -u)" -eq 0 ]] || fail "run as root"
[[ -d /run/systemd/system ]] || fail "systemd is not PID 1"

cleanup() {
  systemctl stop arvedeploy-app-e2e-secret arvedeploy-app-e2e-probe 2>/dev/null || true
  systemctl reset-failed arvedeploy-app-e2e-secret arvedeploy-app-e2e-probe 2>/dev/null || true
}
trap cleanup EXIT

getent group arvedeploy-apps >/dev/null || groupadd --system arvedeploy-apps
install -d -m 0755 /var/lib/arvedeploy /var/cache/arvedeploy
install -d -m 2770 -g arvedeploy-apps "${BUILDS}"
install -d -m 0711 "${RELEASES}"
install -d -m 0750 /etc/arvedeploy
echo "ARVEDEPLOY_MASTER_KEY=control-plane-secret" > /etc/arvedeploy/arvedeploy.env
chmod 0640 /etc/arvedeploy/arvedeploy.env

# Toolchain the sandbox can see (ProtectHome hides /home and /root).
NODE_BIN="$(command -v node)"
NODE_DIR="$(dirname "$(readlink -f "${NODE_BIN}")")"
install -d /opt/arvedeploy-toolchain/node
ln -sfn "${NODE_DIR}" /opt/arvedeploy-toolchain/node/bin
export ARVEDEPLOY_NPM_BIN=/opt/arvedeploy-toolchain/node/bin/npm

# --- 1. Another tenant's application, holding a secret in its environment ---
rel_secret="${RELEASES}/proj_secret/releases/r1"
install -d "${rel_secret}" "${RELEASES}/proj_secret/logs"
printf '#!/bin/sh\nexec sleep 600\n' > "${rel_secret}/app"
chmod 0755 "${rel_secret}/app"
printf 'TENANT_SECRET=tenant-b-secret-value\n' > "${RELEASES}/proj_secret/app.env"
chmod 0600 "${RELEASES}/proj_secret/app.env"
${RUNTIME} start arvedeploy-app-e2e-secret "${rel_secret}" app 41001 \
  "${RELEASES}/proj_secret/app.env" "${RELEASES}/proj_secret/logs/app.log"
for _ in $(seq 1 20); do systemctl is-active --quiet arvedeploy-app-e2e-secret && break; sleep 0.5; done
systemctl is-active --quiet arvedeploy-app-e2e-secret || fail "secret app did not start"
SECRET_PID="$(systemctl show -p MainPID --value arvedeploy-app-e2e-secret)"

# --- 2. Another project's workspace that a malicious build tries to read ---
ws_b="${BUILDS}/proj_b/${SHA_B}"
install -d -m 2770 -g arvedeploy-apps "${ws_b}"
echo "project-b-source" > "${ws_b}/secret.txt"

# --- 3. A malicious build for project A that probes everything it should not see ---
ws_a="${BUILDS}/proj_a/${SHA_A}"
install -d "${ws_a}"
cat > "${ws_a}/package.json" <<'JSON'
{"name":"probe","version":"1.0.0","private":true,"scripts":{"build":"sh probe.sh"}}
JSON
cat > "${ws_a}/probe.sh" <<PROBE
#!/bin/sh
mkdir -p dist
out=dist/result.txt
echo "uid=\$(id -u)" > \$out
[ -e ${ws_b}/secret.txt ] && echo "LEAK_OTHER_WORKSPACE" >> \$out
cat ${ws_b}/secret.txt 2>/dev/null && echo "LEAK_OTHER_WORKSPACE_READ" >> \$out
ls ${RELEASES} >/dev/null 2>&1 && echo "LEAK_RELEASES" >> \$out
cat /etc/arvedeploy/arvedeploy.env >/dev/null 2>&1 && echo "LEAK_CONTROL_PLANE" >> \$out
[ -e /proc/${SECRET_PID} ] && echo "LEAK_SEES_OTHER_PROCESS" >> \$out
grep -qs tenant-b-secret-value /proc/*/environ && echo "LEAK_OTHER_ENVIRON" >> \$out
touch /var/lib/arvedeploy/pwned 2>/dev/null && echo "LEAK_WRITE_OUTSIDE" >> \$out
touch /tmp/probe-tmp && echo "tmp_ok" >> \$out
echo "<h1>ok</h1>" > dist/index.html
echo DONE >> \$out
PROBE

echo "== build project A in the sandbox"
SUDO_UID="$(id -u nobody)" SUDO_GID="$(id -g nobody)" ${BUILD} run "${ws_a}" react-static dist .
result="$(cat "${ws_a}/dist/result.txt")"
echo "${result}"
grep -q '^DONE$' <<<"${result}" || fail "probe did not finish"
grep -q 'LEAK_' <<<"${result}" && fail "build escaped its sandbox"
build_uid="$(sed -n 's/^uid=//p' <<<"${result}")"
[[ "${build_uid}" != 0 ]] || fail "build ran as root"
if id -u arvedeploy-apps >/dev/null 2>&1; then
  [[ "${build_uid}" != "$(id -u arvedeploy-apps)" ]] || fail "build ran as the shared arvedeploy-apps user"
fi
[[ ! -e /var/lib/arvedeploy/pwned ]] || fail "build wrote outside its workspace"
[[ "$(cat "${ws_b}/secret.txt")" == project-b-source ]] || fail "other workspace was modified"

echo "== a second project gets a different build identity"
ws_c="${BUILDS}/proj_c/${SHA_A}"
install -d "${ws_c}"
cp "${ws_a}/package.json" "${ws_c}/"
printf '#!/bin/sh\nmkdir -p dist\nid -u > dist/uid\necho ok > dist/index.html\n' > "${ws_c}/probe.sh"
${BUILD} run "${ws_c}" react-static dist .
[[ "$(cat "${ws_c}/dist/uid")" != "${build_uid}" ]] || fail "two projects shared a build UID"

echo "== a Go build works under the dynamic build user"
GO_BIN="$(command -v go)"
GO_ROOT="$(dirname "$(dirname "$(readlink -f "${GO_BIN}")")")"
install -d /opt/arvedeploy-toolchain
ln -sfn "${GO_ROOT}" /opt/arvedeploy-toolchain/go
ws_go="${BUILDS}/proj_go/${SHA_A}"
install -d "${ws_go}"
printf 'module e2e\n\ngo 1.22\n' > "${ws_go}/go.mod"
printf 'package main\n\nfunc main() {}\n' > "${ws_go}/main.go"
ARVEDEPLOY_GO_BIN=/opt/arvedeploy-toolchain/go/bin/go ${BUILD} run "${ws_go}" go-binary dist .
[[ -x "${ws_go}/out/app" ]] || fail "Go build produced no binary"

echo "== runtime apps are isolated from each other too"
rel_probe="${RELEASES}/proj_probe/releases/r1"
install -d "${rel_probe}" "${RELEASES}/proj_probe/logs"
cat > "${rel_probe}/app" <<'APP'
#!/bin/sh
if grep -qs tenant-b-secret-value /proc/*/environ; then echo LEAK > "$HOME/result"; else echo OK > "$HOME/result"; fi
cat /etc/arvedeploy/arvedeploy.env >/dev/null 2>&1 && echo LEAK_CONTROL_PLANE >> "$HOME/result"
exec sleep 600
APP
chmod 0755 "${rel_probe}/app"
: > "${RELEASES}/proj_probe/app.env"
chmod 0600 "${RELEASES}/proj_probe/app.env"
${RUNTIME} start arvedeploy-app-e2e-probe "${rel_probe}" app 41002 \
  "${RELEASES}/proj_probe/app.env" "${RELEASES}/proj_probe/logs/app.log"
state=/var/lib/arvedeploy/apps/probe/result
for _ in $(seq 1 20); do [[ -s "${state}" ]] && break; sleep 0.5; done
[[ -s "${state}" ]] || fail "runtime probe produced no result"
cat "${state}"
[[ "$(cat "${state}")" == OK ]] || fail "runtime app could read another app's secrets"

echo "PASS: build and runtime sandboxes are isolated"
