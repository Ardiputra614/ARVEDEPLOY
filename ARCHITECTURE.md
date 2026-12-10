# ARVEDEPLOY Architecture (Baseline Audit)

Tanggal: 2026-12-05 (Fase 0)

> Catatan 2026-12-06: dokumen ini adalah snapshot audit Fase 0. Status terkini ada di `IMPLEMENTATION_STATUS.md`. Beberapa batasan di bawah sudah sebagian diperbaiki dan ditandai; jangan membaca snapshot ini sebagai status final.

## Status aktual (berdasarkan source)

### Komponen yang ada

- **Backend API**: Go (`net/http` + `http.ServeMux`), entrypoint `backend/cmd/arvedeploy-api/main.go`.
- **Worker**: proses terpisah `backend/cmd/arvedeploy-worker/main.go` dengan polling job (`Worker.ProcessOnce`).
- **Store**: interface `internal/store/store.go` dengan implementasi `MemoryStore` dan `PostgresStore` (pgxpool).
- **Database migration**: `migrations/001_initial_schema.sql` (PostgreSQL schema; mencakup users/roles/memberships/projects/domains/releases/deployments/logs/env_vars/jobs/audit/notifications/monitoring).
- **Auth/RBAC**: session cookie in-memory (`internal/api/middleware.go`), RBAC berbasis membership (`internal/rbac`).
- **Security primitives**: AES-256-GCM encrypt/decrypt, PBKDF2-SHA256 password hash, GitHub HMAC signature verify, secret masking (`internal/crypto`).
- **Artifact safety**: manifest validation + SHA256 verify + safe tar.gz extraction (`internal/artifact`).
- **Runtime/Nginx helpers**: symlink switch untuk static release (`internal/runtime`) dan render/apply Nginx config dengan validasi hostname (`internal/nginx`).
- **Admission control**: disk/memory checks (`internal/admission`).
- **Dashboard**: React + Vite SPA (`dashboard/src/*`) memanggil API `/api/v1/*`.
- **Installer/scripts**: `scripts/install.sh` (Ubuntu, install Postgres/Nginx, setup env/systemd), backup/restore/uninstall scripts.
- **Packaging/deploy**: `Dockerfile`, `docker-compose.yml`, systemd/nginx templates di `deploy/`.

### Batasan arsitektur aktual (penting)

1. **Belum sesuai target NEXTSTEP**: target menyebut React + Go + Gin + SQLite default; implementasi saat ini Go `net/http` dan installer default Postgres.
2. ~~**Default credential/bootstrap tidak aman**~~ — sudah diperbaiki: bootstrap hanya via env, fail-closed di production.
3. **Mode non-Postgres tidak end-to-end**: API dan worker membuat store terpisah; jika memory mode, job tidak tershared.
4. **Deployment engine** — sebagian diperbaiki: pipeline static dan `go-binary` (artifact upload → materialize → start/health → switch → rollback) sudah ada dan lulus unit test; checkout/build dari source, systemd/cgroup, dan e2e host belum ada.
5. ~~**Session in-memory**~~ — sudah diperbaiki: session store-backed dengan hash token; integration Postgres belum diuji.
6. **GitHub integration belum ada**: baru ada endpoint webhook generik dengan verifikasi signature dan create deployment; belum GitHub App install/repo picker/token management.
7. **Model/schema drift** — sebagian diperbaiki: migration `003` menambah `repo_full_name` dan auto-create repository; belum diuji di Postgres nyata.

## Target arsitektur (arah, sesuai NEXTSTEP)

- Frontend React (tetap).
- Backend Go (pertahankan; evaluasi Gin hanya jika memberi nilai nyata; hindari rewrite).
- **DB internal ARVEDEPLOY: SQLite default** untuk metadata/control plane.
- PostgreSQL/MySQL hanya sebagai layanan opsional untuk aplikasi user.
- Reverse proxy Nginx/Caddy sesuai kebutuhan; saat ini Nginx sudah ada.
- Deployment native runtime default; Docker opsional.
- GitHub App untuk integrasi repo.
- Job queue persisten ringan (SQLite-backed) dengan recovery.
- Single VPS first, desain tidak menghalangi multi-server.

## Komponen target (bertahap)

```text
[React Dashboard]
      |
      v
[Arvedeploy API] ---- auth/rbac/audit/config ---- [SQLite internal]
      |                         |
      |                         +---- secrets/env (encrypted)
      |
      +---- enqueue deploy job --> [Job Queue]
                                        |
                                        v
                                 [Arvedeploy Worker]
                                        |
                                        +--> source checkout / artifact validate
                                        +--> build (isolated)
                                        +--> prepare release dir
                                        +--> start candidate runtime
                                        +--> health check
                                        +--> switch traffic (nginx/symlink/runtime)
                                        +--> verify / rollback

[Managed App Runtime]
  /var/lib/arvedeploy/projects/<id>/
    releases/<release-id>/
    current -> releases/<release-id>
    shared/
    logs/
```

## Batasan keamanan arsitektur yang harus dipenuhi

- Tidak ada default credential.
- Secret/config wajib tervalidasi saat production.
- Session/auth aman dan sesuai mode deployment.
- Semua endpoint resource-scope memakai authz+tenant/project check.
- Webhook signature wajib; event idempotent.
- Artifact upload/deploy harus authenticated dan terotorisasi.
- Build/runtime dipisah privilege; hindari root untuk app runtime.
- Docker socket tidak diekspos ke komponen tidak tepercaya.
- DB internal dan DB aplikasi user dipisah.

## Keputusan audit Fase 0

- Pertahankan Go + React + struktur modul yang ada.
- Prioritaskan perbaikan P0 security foundation sebelum fitur baru.
- Rencanakan migrasi bertahap ke SQLite-default control plane (tanpa memaksa Postgres app DB).
- Jangan klaim fitur GitHub/deploy/rollback production-ready sampai diuji end-to-end.
