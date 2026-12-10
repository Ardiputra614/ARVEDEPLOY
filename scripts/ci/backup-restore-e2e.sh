#!/usr/bin/env bash
# End-to-end test for scripts/backup.sh and scripts/restore.sh against a real
# local PostgreSQL. Run as root on a disposable machine (CI runner).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DB=arvedeploy_e2e
ETC=$(mktemp -d)/etc_arvedeploy
BACKUPS=$(mktemp -d)
export ARVEDEPLOY_DB_NAME="${DB}" ARVEDEPLOY_ETC_DIR="${ETC}" ARVEDEPLOY_BACKUP_DIR="${BACKUPS}"
export ARVEDEPLOY_RELEASES_ROOT="$(mktemp -d)"
export ARVEDEPLOY_APPS_STATE_DIR="$(mktemp -d)"
export ARVEDEPLOY_BACKUP_PASSPHRASE='correct horse battery staple'

psql_db() { su - postgres -c "psql -v ON_ERROR_STOP=1 -qAt -d ${DB} -c $(printf '%q' "$1")"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

su - postgres -c "dropdb --if-exists ${DB}"
su - postgres -c "dropuser --if-exists arvedeploy_e2e_owner" || true
su - postgres -c "createuser arvedeploy_e2e_owner"
su - postgres -c "createdb -O arvedeploy_e2e_owner ${DB}"
for f in "${REPO_ROOT}"/migrations/*.sql; do
  su - postgres -c "psql -v ON_ERROR_STOP=1 -q -d ${DB}" < "${f}" > /dev/null
done
psql_db "ALTER TABLE projects OWNER TO arvedeploy_e2e_owner"
psql_db "INSERT INTO projects (id, name, slug, repo_full_name, branch, preset, status, health_check_path, health_check_status, retention_count)
         VALUES ('proj_keep', 'Keep', 'keep', 'acme/keep', 'main', 'react-static', 'active', '/', 200, 3)"
mkdir -p "${ETC}"
echo "ARVEDEPLOY_MASTER_KEY=original" > "${ETC}/arvedeploy.env"
chmod 0640 "${ETC}/arvedeploy.env"
mkdir -p "${ARVEDEPLOY_APPS_STATE_DIR}/blog/wordpress/uploads/2026/12"
echo "photo-bytes" > "${ARVEDEPLOY_APPS_STATE_DIR}/blog/wordpress/uploads/2026/12/photo.jpg"
chown 61234:0 "${ARVEDEPLOY_APPS_STATE_DIR}/blog/wordpress/uploads/2026/12/photo.jpg"

echo "== backup"
bash "${REPO_ROOT}/scripts/backup.sh"
ARCHIVE="$(ls "${BACKUPS}"/arvedeploy-backup-*.tar.gz.enc)"
[[ "$(stat -c %a "${ARCHIVE}")" == 600 ]] || fail "archive must be mode 0600"
[[ "$(stat -c %a "${BACKUPS}")" == 700 ]] || fail "backup dir must be mode 0700"
! grep -aq "original" "${ARCHIVE}" || fail "archive is not encrypted"
ls "${BACKUPS}"/*.partial 2>/dev/null && fail "partial archive left behind"

echo "== short passphrase is rejected"
if ARVEDEPLOY_BACKUP_PASSPHRASE=short bash "${REPO_ROOT}/scripts/backup.sh" 2>/dev/null; then fail "short passphrase accepted"; fi

echo "== verify"
bash "${REPO_ROOT}/scripts/restore.sh" --verify "${ARCHIVE}" | tee /tmp/verify.out
grep -q "Backup verified" /tmp/verify.out || fail "verify did not succeed"
grep -q "app state files: 1" /tmp/verify.out || fail "app state was not included"

echo "== damage the system"
psql_db "DELETE FROM projects WHERE id = 'proj_keep'"
echo "ARVEDEPLOY_MASTER_KEY=changed" > "${ETC}/arvedeploy.env"
rm -rf "${ARVEDEPLOY_APPS_STATE_DIR:?}/blog"
echo junk > "${ARVEDEPLOY_APPS_STATE_DIR}/junk"

echo "== wrong passphrase changes nothing"
if ARVEDEPLOY_BACKUP_PASSPHRASE='wrong passphrase!!' bash "${REPO_ROOT}/scripts/restore.sh" "${ARCHIVE}" 2>/dev/null; then
  fail "restore with wrong passphrase succeeded"
fi
[[ "$(psql_db "SELECT count(*) FROM projects WHERE id = 'proj_keep'")" == 0 ]] || fail "wrong passphrase must not touch the database"
grep -q changed "${ETC}/arvedeploy.env" || fail "wrong passphrase must not touch config"

echo "== restore"
bash "${REPO_ROOT}/scripts/restore.sh" "${ARCHIVE}"
[[ "$(psql_db "SELECT name FROM projects WHERE id = 'proj_keep'")" == "Keep" ]] || fail "project row not restored"
[[ "$(psql_db "SELECT tableowner FROM pg_tables WHERE tablename = 'projects'")" == "arvedeploy_e2e_owner" ]] || fail "table ownership not preserved"
grep -q original "${ETC}/arvedeploy.env" || fail "config not restored"
photo="${ARVEDEPLOY_APPS_STATE_DIR}/blog/wordpress/uploads/2026/12/photo.jpg"
[[ "$(cat "${photo}" 2>/dev/null)" == photo-bytes ]] || fail "app uploads not restored"
[[ "$(stat -c %u "${photo}")" == 61234 ]] || fail "app file ownership not preserved"
[[ ! -e "${ARVEDEPLOY_APPS_STATE_DIR}/junk" ]] || fail "state dir must be replaced, not merged"
[[ "$(psql_db "SELECT max(version) FROM schema_migrations")" -ge 5 ]] || fail "schema_migrations not restored"

echo "== re-applying migrations after restore is a no-op"
for f in "${REPO_ROOT}"/migrations/*.sql; do
  su - postgres -c "psql -v ON_ERROR_STOP=1 -q -d ${DB}" < "${f}" > /dev/null
done

echo "PASS: backup/restore end-to-end"
