# ARVEDEPLOY Implementation Plan

Tanggal: 2026-12-05  
Basis: `NEXTSTEP.md` + audit Fase 0.

## Aturan eksekusi

- Kerja di branch `feature/arvedeploy-production-ready`.
- Jangan deploy ke production / jangan ubah host production.
- Urutan: Security → Deployment Engine → GitHub Auto Deploy → Server Panel → Runtime/DB Manager → Reliability → UI/UX → Release Hardening.
- Tiap fase: implementasi nyata + test relevan + update `IMPLEMENTATION_STATUS.md`.

## Fase 0 — Baseline audit (selesai sebagian/dokumen)

- [x] Inventaris struktur backend/frontend/migrations/scripts/docker/CI.
- [x] Jalankan baseline test/build yang tersedia.
- [x] Buat `CODE_REVIEW.md`, `ARCHITECTURE.md`, `IMPLEMENTATION_PLAN.md`, `IMPLEMENTATION_STATUS.md`.
- [ ] Verifikasi CI workflow isi (`ci-cd.yml`, `release.yml`) dan gap test lebih detail (lanjut saat Fase 8).

**Acceptance:** temuan P0-P3 dengan bukti, baseline test tercatat.

## Fase 1 — Security foundation (prioritas berikutnya)

1. **Hapus default credential** (`admin@a.com/password`) dari startup.
2. **Bootstrap admin aman**: mekanisme first-run (CLI/setup token/env one-time) + paksa password kuat; buat membership owner/global.
3. **Config validation**: wajib `ARVEDEPLOY_MASTER_KEY` valid saat mode aman/production; webhook secret wajib saat webhook aktif; jangan pakai key nol.
4. **Proteksi endpoint artifact upload**: auth + RBAC (`deploy:trigger`/project scope) + audit + validasi project.
5. **Trusted proxy / rate limit**: config trusted proxies; perbaiki `clientIP`; limiter cleanup.
6. **Session strategy**: ganti in-memory session dengan penyimpanan persisten minimal (SQLite-backed session) atau token strategy yang restart-safe untuk single node.
7. **Authz audit**: audit login success/fail, logout, project/deploy/domain/env/artifact actions.
8. **Input/authorization hardening**: review semua handler untuk project scoping; perbaiki monitoring auth logic.
9. **Secret handling**: pastikan error/log tidak bocor secret; redaction tests.

**Tests:** unit tests auth/session/rbac/config/trusted-proxy/artifact auth; update existing API tests.

## Fase 2 — Core server panel (bertahap)

- Inventory service/process/file/log endpoints dengan path allowlist.
- Website/app manager CRUD minimal.
- Monitoring/status endpoints aman.
- Hindari operasi destruktif host tanpa konfirmasi.

## Fase 3 — Deployment engine (inti)

1. Definisikan model release/deployment nyata (artifact staged -> release dir).
2. Persistent queue + worker recovery (SQLite).
3. Pipeline: validate -> prepare release -> start candidate -> health check -> switch -> verify.
4. Atomic switch (symlink/nginx/systemd) dan rollback runtime nyata.
5. Retention, logs, timeout, resource limits.
6. Failure handling: jangan sentuh active release.

**Tests:** pipeline success/fail/rollback dengan fake runtime/switcher; health-check gating.

## Fase 4 — GitHub integration

- GitHub App install/connect flow (state aman), repo picker, branch list.
- Simpan installation/token metadata terenkripsi.
- Webhook signature + event/repo/installation/branch validation + idempotency.
- Manual/auto deploy trigger.
- Disconnect/revoke.

## Fase 5 — Runtime & DB manager

- Runtime detection/config review untuk Node/Go/PHP/Python.
- DB aplikasi user opsional (Postgres/MySQL) dengan konfirmasi.
- Docker opsional, tanpa docker.sock exposure.

## Fase 6 — Reliability & multi-user

- Org/team/project permissions lengkap.
- Job retry/backoff/idempotency/cancellation.
- Backup/restore verification.
- Resource limits & retention cleanup.

## Fase 7 — UI/UX

- Perbaiki dashboard agar sesuai fitur nyata.
- Halaman: overview/projects/import repo/deploy history/logs/domains/runtime/db/backups/settings.
- Loading/error/empty states, no fake UI.

## Fase 8 — Testing, hardening, release

- Go unit/integration tests, frontend lint/build/tests.
- Migration tests (SQLite default), adapter tests seperlunya.
- Security regression tests.
- Installer/release artifact checks.
- Update `TEST_REPORT.md`, `INSTALLATION.md`, `RELEASE_CHECKLIST.md`, `SECURITY_REVIEW.md`.

## Risiko / keputusan terbuka

- Existing codebase menggunakan Postgres schema; migrasi ke SQLite-default butuh desain migrasi yang hati-hati.
- Gin disebut target; rewrite tidak wajib. Keputusan: pertahankan net/http kecuali ada kebutuhan kuat.
- Host-level operations (nginx/systemd/certbot) butuh environment test terisolasi; jangan jalankan di host production.
