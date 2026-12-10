# ARVEDEPLOY Code Review (Phase 0 Baseline)

Tanggal audit: 2026-12-05  
Branch kerja: `feature/arvedeploy-production-ready`  
Ruang lingkup: audit source aktual (backend Go, dashboard React, migration, installer, Docker/compose, CI, docs). Tidak ada deployment ke production.

## Baseline yang dijalankan

- `cd backend && go test ./...` ✅ lulus (package dengan test: `internal/api`, `internal/artifact`, `internal/crypto`, `internal/nginx`, `internal/rbac`, `internal/worker`; package lain tidak memiliki test). Catatan: run pertama gagal karena state `go.mod/go.sum` yang sedang berubah di working tree; setelah itu build/test lulus.
- `cd dashboard && npm run build` ✅ lulus (Vite build sukses).
- Baseline runtime/integration end-to-end tidak dijalankan (butuh PostgreSQL/host services/privilege). Belum diverifikasi.

## Ringkasan

Codebase memiliki pondasi awal (API Gin-less net/http, store interface + memory/postgres, RBAC dasar, crypto AES-GCM/PBKDF2, validasi artifact, worker pipeline sederhana, dashboard React). Namun **belum production-ready**. Ada blocker keamanan P0 (default credential, secret default, endpoint artifact tanpa auth, trust X-Forwarded-For, session in-memory tidak persist), gap deployment engine (rollback tidak switch traffic/runtime, pipeline belum real build/start/switch), dan mismatch arsitektur/dokumen dengan target NEXTSTEP (Go+Gin disebut di plan target, implementasi saat ini net/http; PostgreSQL diwajibkan installer meski target internal SQLite default; GitHub integration belum ada).

## Temuan (diklasifikasikan)

### P0 — Blocker keamanan / correctness

| ID | Temuan | Bukti (file/lokasi) | Dampak | Rekomendasi |
|---|---|---|---|---|
| P0-1 | Admin default hardcoded dibuat saat startup dengan password `password`. | `backend/cmd/arvedeploy-api/main.go` membuat user `admin@a.com` + `HashPassword("password")` setiap start. | Kompromi penuh jika service terekspos. | Hapus default credential. Buat bootstrap admin aman (one-time setup token / CLI / env yang dipaksa unik) dan wajib ganti password. |
| P0-2 | Master key enkripsi default ke 32 byte nol bila `ARVEDEPLOY_MASTER_KEY` kosong; config tidak menolak. | `backend/internal/api/server.go` `NewServer`: jika key kosong pakai `make([]byte,32)`. `backend/internal/config/config.go` tidak memvalidasi master key/webhook secret. | Secret env terenkripsi dengan key nol / konfigurasi tidak aman dapat jalan di production. | Wajibkan master key valid (32 byte hex) di production; fail-fast saat invalid/missing. Dukungan dev harus eksplisit. |
| P0-3 | Endpoint upload artifact tidak autentikasi/otorisasi. | `backend/internal/api/server.go` router: `POST /api/v1/artifacts` dipasang tanpa `requireAuth`; handler tidak cek project ownership/permission. | Pihak tak terautentikasi bisa upload artifact ke staging path project. | Lindungi dengan auth+RBAC+project scope; validasi project ada dan user berizin; batasi path dan audit. |
| P0-4 | Rate limiting login/webhook mempercayai `X-Forwarded-For` langsung. | `backend/internal/api/middleware.go` `clientIP()` mengambil XFF pertama tanpa trusted-proxy check. | Bypass rate limit / spoof IP. | Tambah trusted proxy config; hanya hormati XFF dari proxy tepercaya, fallback ke RemoteAddr. |
| P0-5 | Session hanya in-memory. | `backend/internal/api/middleware.go` `SessionManager` map in-memory; tidak persist. | Logout paksa saat restart, tidak cocok untuk multi-instance; juga session fixation/cleanup terbatas. | Untuk single-node MVP gunakan store persisten (SQLite) / signed session + server-side revocation; dokumentasikan batasan. |
| P0-6 | Admin bootstrap tidak memberi membership/role; user baru juga tidak punya membership. | `main.go` membuat user saja. Tidak ada bootstrap membership owner/admin. RBAC `authorize()` menolak jika tidak ada membership grant. | Akun admin default tidak bisa mengakses endpoint terproteksi (denial of function) / model akses tidak jelas. | Bootstrap owner membership secara eksplisit; alur create user+membership yang aman. |
| P0-7 | Webhook secret bisa kosong dan verifikasi gagal-closed tapi config tidak memaksa; endpoint tetap publik by design namun butuh secret kuat. | `config.WebhookSecret` boleh kosong; `VerifyGitHubSignature` return false saat kosong (baik), tapi deployment akan selalu 401 tanpa penjelasan operasional. | Misconfigurasi diam-diam / integrasi tidak aman. | Validasi config saat GitHub webhook diaktifkan; tampilkan status konfigurasi di health/config check internal. |
| P0-8 | Rollback hanya mengubah DB active release, tidak melakukan switch traffic/runtime. | `backend/internal/api/server.go` `handleRollback`: `SetActiveRelease` + update status, tanpa `Switcher.Revert`/health check/runtime action. | Klaim rollback palsu; traffic bisa tetap ke release lama/baru yang salah. | Implement rollback runtime+traffic atomik + verifikasi health (Fase 3). |

### P1 — Keamanan/keandalan tinggi

| ID | Temuan | Bukti | Dampak | Rekomendasi |
|---|---|---|---|---|
| P1-1 | API dan worker terpisah proses tapi memakai MemoryStore saat DSN kosong; state tidak shared. | `cmd/arvedeploy-api/main.go` dan `cmd/arvedeploy-worker/main.go` keduanya buat store sendiri. | Di mode non-Postgres, deploy/job tidak pernah diproses end-to-end. | Default ke SQLite internal tunggal (sesuai NEXTSTEP) atau larang mode split-process tanpa shared store. |
| P1-2 | Worker pipeline tidak menjalankan build/checkout artifact nyata; hanya membuat release metadata path dan health-check. | `backend/internal/worker/worker.go` membuat `ArtifactPath` dari data dir + deployment id, tidak extract/use staged artifact. | "Deploy" tidak men-deploy artefak nyata. | Bangun pipeline artifact->release nyata dengan validasi, extract, start, switch. |
| P1-3 | Health check runtime terbatas: static hanya symlink; port 0 dianggap sukses. | `worker/httpHealthChecker` return nil bila `release.Port==0`; `localSwitcher` hanya static symlink. | Non-static preset tidak benar-benar di-start/di-verify. | Implement runtime manager per preset, port allocation, process supervision, health check real. |
| P1-4 | Tidak ada CSRF token issuance/rotation endpoint yang jelas selain login response; cookie/session model perlu hardening. | Login set cookie session + return csrf_token; tidak ada endpoint refresh/mechanism. | Risiko UX/security mismatch pada SPA. | Definisikan model auth SPA (cookie+CSRF double-submit/session token) secara konsisten. |
| P1-5 | CORS tidak terlihat; dashboard origin/CSRF assumptions tidak terdokumentasi. | `api/server.go` tidak set CORS. | Integrasi frontend/dev bisa mendorong konfigurasi tidak aman nanti. | Tambah kebijakan origin eksplisit untuk dev/prod. |
| P1-6 | Postgres store tidak mengimplementasikan beberapa perilaku penting (transaction/locking/project scoping konsisten) dan tidak punya test. | `internal/store/postgres_store.go` (sebagian dibaca) query langsung; tidak ada test. | Risiko bug data/race di production. | Tambah integration tests + tx untuk operasi kritikal. |
| P1-7 | Installer memasang PostgreSQL secara default dan membuat DB/user/password otomatis; juga menulis DSN ke env file. | `scripts/install.sh` install postgres, create user/db, apply migration. | Bertentangan dengan prinsip "SQLite default, PostgreSQL opsional untuk app user". | Rework installer sesuai target arsitektur; pisahkan DB internal vs DB app user. |
| P1-8 | Docker compose mengekspos docker.sock ke container API (`/var/run/docker.sock:/var/run/docker.sock:ro`). | `docker-compose.yml`. | Socket exposure meningkatkan risiko privilege escalation. | Hindari mount docker.sock; jika dibutuhkan, isolasi komponen builder khusus dengan threat model. |
| P1-9 | `docker-compose.yml` memakai default password lemah (`changeme`) dan ekspansi shell tidak valid untuk env default. | `POSTGRES_PASSWORD:-changeme`, `MASTER_KEY:-$(openssl rand -hex 32)`. | Secret lemah/misconfig. | Hapus default lemah; gunakan .env yang dihasilkan aman / secrets manager. |
| P1-10 | Tidak ada audit untuk banyak aksi sensitif (login gagal/sukses, deploy cancel, domain verify, artifact upload). | `server.go` hanya audit sebagian. | Jejak forensik kurang. | Tambah audit event konsisten (tanpa secret). |

### P2 — Kualitas/produk/maintainability

| ID | Temuan | Bukti | Dampak | Rekomendasi |
|---|---|---|---|---|
| P2-1 | Docs produk mengklaim fitur yang belum ada/berbeda (GitLab webhook, cgroups, Let's Encrypt siap penuh, dll.). | `README.md`, docs lain. | Ekspektasi palsu. | Sinkronkan docs dengan implementasi aktual. |
| P2-2 | Dashboard masih MVP sempit; banyak fitur target NEXTSTEP belum ada (repo picker GitHub App, timeline build logs real, settings/team, DB manager). | `dashboard/src/App.tsx`. | UX belum memenuhi target. | Bangun bertahap sesuai fase. |
| P2-3 | Tidak ada CI workflow yang menjalankan go test/dashboard build pada PR/push (yang ada: ci-cd/pages/release; perlu verifikasi isi). | `.github/workflows/` berisi `ci-cd.yml`, `pages.yml`, `release.yml` (isi belum diaudit penuh). | Regresi mudah lolos. | Tambah CI test/lint/build sederhana. |
| P2-4 | Observability terbatas (tidak ada metrics endpoint Prometheus, structured audit lengkap, request id). | API/worker code. | Sulit debug/operasi. | Tambah logging/audit/health metrics bertahap. |
| P2-5 | Schema/model mismatch risiko: projects table tidak punya `repo_full_name` tapi model/store memory pakai; Postgres store queries tidak memilih `repo_full_name`. | `migrations/001_initial_schema.sql` projects tanpa repo_full_name; `models.Project` punya `RepoFullName`; `postgres_store` scan project tanpa kolom itu. | Bug runtime di mode Postgres. | Selaraskan schema/model/store/migration. |

### P3 — Minor / backlog

| ID | Temuan | Bukti | Rekomendasi |
|---|---|---|---|
| P3-1 | `MemoryStore` env delete returns ErrNotFound only when missing key but message/API maps to 404 generically; small UX. | store/api. | Rapikan error mapping. |
| P3-2 | Tidak ada lint/format config frontend/backend yang terdokumentasi. | repo root. | Tambah make targets/CI lint. |
| P3-3 | `cmd` binaries tidak punya test smoke. | backend cmd. | Tambah smoke/integration tests. |

## Risiko belum terverifikasi

- Perilaku nyata Nginx reload/certbot/systemd di host (butuh host environment/privilege).
- Postgres store runtime correctness (tidak ada integration test).
- Recovery job setelah restart (ada lease fields, tapi end-to-end belum diuji).
- Keamanan extract artifact terhadap kasus edge symlink/hardlink sudah ada di validator, tapi belum diintegrasikan penuh ke flow deploy.

## Prioritas perbaikan (sesuai NEXTSTEP)

1. Fase 1 Security foundation: hilangkan default credential, wajibkan secret config, authz artifact upload, trusted proxy, session strategy, audit, hardening input.
2. Fase 3 Deployment engine: pipeline real artifact->release->start->healthcheck->switch->verify->rollback.
3. Fase 4 GitHub integration: GitHub App/webhook idempotent.
4. Fase 2/5 Server panel + runtime/db manager sesuai arsitektur SQLite-default.
5. Fase 6-8 reliability, UI, tests, release hardening.
