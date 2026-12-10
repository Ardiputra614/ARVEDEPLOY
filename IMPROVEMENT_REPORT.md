# ARVEDEPLOY Improvement Report — Final Security Hardening

Tanggal: 2026-12-06

Branch kerja: `main` (perubahan belum di-commit)

Lingkungan: workspace lokal Linux Mint 21.3 + PostgreSQL 14 sementara di `/tmp`.
**Tidak ada** installer, migrasi, deployment, atau perubahan konfigurasi yang dijalankan pada host produksi. Tidak ada push/merge/deploy.

---

## 1. Ringkasan eksekutif

Hardening ini memperbaiki isolasi runtime, immutability release, privilege Nginx/Certbot, dan menemukan **tiga bug PostgreSQL nyata** yang tidak terdeteksi oleh memory store. Semua test Go, test integrasi PostgreSQL (terhadap instance sementara), `go vet`, `go build`, `gofmt`, `tsc`, dan build dashboard lulus.

Status jujur:

- **Layak masuk staging:** ya, dengan syarat host E2E dijalankan.
- **Layak produksi:** belum. Host E2E (systemd/cgroup nyata, nginx reload, certbot issuance, sudo boundary, reboot), benchmark 1 vCPU/2 GB, dan pembuktian zero-downtime di bawah traffic nyata belum dilakukan.

---

## 2. Temuan awal dan tingkat risiko

| # | Risiko | Temuan | Dampak | Status |
|---|---|---|---|---|
| 1 | **P0** | Semua aplikasi native memakai identitas bersama `arvedeploy-apps` dan group bersama. | Aplikasi A dapat membaca source/release aplikasi B. | **Diperbaiki**: `DynamicUser=yes` + group per project. |
| 2 | **P0** | `ReadWritePaths=<release>` membuat release dapat ditulis saat runtime. | Aplikasi dapat mengubah executable/source-nya sendiri. | **Diperbaiki**: release `ReadOnlyPaths`, state/cache terpisah. |
| 3 | **P0** | Worker punya `ReadWritePaths` ke seluruh `/etc/nginx`, `/etc/letsencrypt`, `/var/lib/letsencrypt`, `/var/www/certbot`, `/var/log/letsencrypt`. | Worker yang dikompromikan dapat mengubah konfigurasi host/SSL. | **Diperbaiki**: worker hanya menulis `/etc/nginx/arvedeploy.d`; certbot menulis sebagai root lewat wrapper. |
| 4 | **P0** | `CreateDeployment` menulis `release_id=''` ke kolom FK nullable. | Setiap deployment di PostgreSQL nyata gagal (`23503`). Memory store menyembunyikannya. | **Diperbaiki**: `NULL` untuk release kosong. |
| 5 | **P0** | `AcquireNextJob` return sebelum commit saat tidak ada kandidat, sehingga recovery lease dan status `FAILED`/`dead_letter` di-rollback. | Job/deployment macet selamanya setelah worker crash. | **Diperbaiki**: commit recovery walau tidak ada job. |
| 6 | **P1** | Migration `004` tidak menulis `schema_migrations` versi 4. | Pelacakan versi salah; migrasi dianggap belum jalan. | **Diperbaiki**. |
| 7 | **P0** | Release static tidak dapat ditembus user Nginx (`www-data`) karena parent `0750`. | Deployment `react-static` berpotensi 403 di host nyata. | **Diperbaiki**: `PrepareStaticRelease` + parent traversable. |
| 8 | **P1** | `project_id` nullable pada notifications/monitoring ditulis `''` dan di-scan ke `string`. | FK violation untuk notifikasi global; scan NULL error. | **Diperbaiki**: `NULL` saat kosong + `COALESCE`. |
| 9 | **P1** | Site Nginx hasil worker tidak punya penanda; uninstaller belum menghapus include dir baru. | Risiko salah hapus / sisa konfigurasi. | **Diperbaiki**: marker `Managed by ARVEDEPLOY` + uninstaller aman. |
| 10 | **P1** | Dokumentasi masih menyebut user bersama, `sites-enabled`, dan release writable. | Operator salah paham model keamanan. | **Diperbaiki** di seluruh dokumen. |
| 11 | **P2** | `ARVEDEPLOY_BUILD_CONCURRENCY` hanya dilaporkan, tidak dipakai sebagai gate; queue DB tidak dibatasi. | Build tetap serial karena satu loop worker, tetapi queue bisa tumbuh. | **Belum diperbaiki**; dilaporkan sebagai known risk. |
| 12 | **P2** | Build masih berbagi user `arvedeploy-apps`; workspace di-chown ke worker setelah build. | Build paralel (jika suatu saat diaktifkan) berpotensi saling baca workspace. | **Mitigasi**: worker serial + workspace `0750`; belum isolasi penuh per build. |
| 13 | **P2** | Worker membaca expiry sertifikat dari `/etc/letsencrypt/live` yang biasanya `0700 root`. | Status expiry SSL bisa gagal dibaca (fail-closed, bukan kebocoran). | **Belum diperbaiki**; perlu helper read-only/ACL. |
| 14 | **P2** | Zero-downtime sejati belum dibuktikan dengan traffic nyata. | Klaim zero-downtime tidak boleh dibuat. | **Dilaporkan**, tidak diklaim. |

---

## 3. Perubahan yang dilakukan

### 3.1 Isolasi per aplikasi (P0)

- `scripts/arvedeploy-runtime`
  - `DynamicUser=yes` memberi UID transient per unit.
  - Group per project: `arvedeploy-app-<key>` (maks. 31 karakter) dibuat oleh helper sebagai root.
  - `SupplementaryGroups=<group project>`; tidak ada lagi group bersama `arvedeploy-apps`.
  - Release di-`chgrp` ke group project, direktori `0750`, file `0640`, executable `0750`; world access dihapus.
  - Parent `/var/lib/arvedeploy` dan `/var/lib/arvedeploy/releases` traversable (`o+x`) tetapi tidak listable.
  - `ReadOnlyPaths=<release>`; `ReadWritePaths=/var/lib/arvedeploy/apps/<key> /var/cache/arvedeploy/apps/<key>`.
  - State/cache per project dimiliki `root:<group project>` mode `0770`, sehingga release lama dan baru dapat overlap saat switch tanpa saling mengubah ownership.
  - `HOME` dan `XDG_CACHE_HOME` diarahkan ke state/cache per project.
- `backend/internal/runtime/process.go`
  - `systemdEnv` menghapus `HOME` dari `EnvironmentFile` agar tidak menimpa `HOME` yang diset helper.
- `backend/internal/runtime/manager.go`
  - `appKey`/`appGroup` deterministik, harus sama dengan helper.
  - `RenderSystemdUnit` memakai group/state per project dan `ReadWritePaths` state/cache.
- `backend/internal/runtime/systemd_helper_test.go`, `process_test.go`, `manager_test.go`
  - Assertion positif/negatif untuk DynamicUser, group per project, release read-only, tidak ada `StateDirectory`/`CacheDirectory`, dan tidak ada `ReadWritePaths=<release>`.

### 3.2 Immutable release dan static serving (P0)

- `backend/internal/runtime/manager.go`
  - `PrepareStaticRelease`: release static dibuat `0755`/`0644` (aset publik), project dir `0751`, parent traversable; symlink ditolak.
  - `SwitchStaticSymlink` memanggil `PrepareStaticRelease` sebelum symlink atomik.
- Native release tetap privat per project; static release bersifat publik karena memang disajikan Nginx.

### 3.3 Nginx dan Certbot privilege (P0)

- `backend/internal/config/config.go`: default `NginxSitesDir` → `/etc/nginx/arvedeploy.d`.
- `backend/internal/nginx/manager.go`: site diawali `# Managed by ARVEDEPLOY. Do not edit by hand.`
- `deploy/systemd/arvedeploy-api.service`, `arvedeploy-worker.service`:
  - `ReadWritePaths` hanya `/var/lib/arvedeploy /var/log/arvedeploy /run/arvedeploy /etc/nginx/arvedeploy.d`.
- `scripts/install.sh`:
  - Membuat `/etc/nginx/arvedeploy.d` (owner `arvedeploy`, `0750`).
  - Menambahkan include `/etc/nginx/conf.d/arvedeploy-sites.conf`.
  - Memigrasikan file `proj_[0-9a-f]*.conf` reguler dari `sites-enabled`; symlink tidak disentuh.
  - Menulis/meng-update `ARVEDEPLOY_NGINX_SITES_DIR`.
  - Cek konflik domain mencakup include dir baru.
  - `/var/lib/arvedeploy` dan `/releases` dibuat `0711` (traversable, tidak listable).
- `deploy/nginx/arvedeploy.conf.tmpl`: marker managed.
- `scripts/uninstall.sh`: menghapus hanya vhost/include/site milik ARVEDEPLOY, memvalidasi `nginx -t`, tidak menghapus default site/data/DB.

### 3.4 PostgreSQL integration (P0)

- `backend/internal/store/postgres_integration_test.go` (baru):
  - Skip tanpa `ARVEDEPLOY_TEST_POSTGRES_DSN`.
  - Setiap test membuat schema sendiri dan menghapusnya; tidak menyentuh data existing.
  - Menguji migrasi dari kosong, upgrade 001→004 (termasuk backfill `repo_full_name`), tenant scoping, session, GitHub connection, job lease/recovery, atomic active release, dan error database.
- `backend/internal/store/postgres_store.go`:
  - `release_id`/`project_id` nullable disimpan `NULL` saat kosong.
  - SELECT memakai `COALESCE` agar scan aman.
  - `AcquireNextJob` selalu commit recovery.
- `migrations/004_source_build.sql`: mencatat versi 4.
- `.github/workflows/ci-cd.yml`: job `postgres-integration` dengan service PostgreSQL 16.

### 3.5 Dokumentasi

- `SECURITY_REVIEW.md`, `IMPLEMENTATION_STATUS.md`, `TEST_REPORT.md`, `README.md`, `docs/SECURITY.md`, `docs/INSTALL.md`, `docs/DEPLOYMENT.md`, `docs/ARCHITECTURE.md` disinkronkan dengan model baru.

---

## 4. File yang berubah

Backend:
- `backend/internal/config/config.go`
- `backend/internal/nginx/manager.go`
- `backend/internal/runtime/manager.go`
- `backend/internal/runtime/process.go`
- `backend/internal/runtime/process_test.go`
- `backend/internal/runtime/manager_test.go`
- `backend/internal/runtime/systemd_helper_test.go`
- `backend/internal/store/postgres_store.go`
- `backend/internal/store/postgres_integration_test.go` (baru)

Deploy/scripts:
- `scripts/arvedeploy-runtime`
- `scripts/install.sh`
- `scripts/uninstall.sh`
- `deploy/systemd/arvedeploy-api.service`
- `deploy/systemd/arvedeploy-worker.service`
- `deploy/nginx/arvedeploy.conf.tmpl`
- `migrations/004_source_build.sql`
- `.github/workflows/ci-cd.yml`

Dokumentasi:
- `IMPROVEMENT_REPORT.md`, `SECURITY_REVIEW.md`, `IMPLEMENTATION_STATUS.md`, `TEST_REPORT.md`
- `README.md`, `docs/SECURITY.md`, `docs/INSTALL.md`, `docs/DEPLOYMENT.md`, `docs/ARCHITECTURE.md`

---

## 5. Test yang lulus

Dijalankan di workspace lokal:

- `cd backend && go test -count=1 ./...` ✅ semua paket lulus (Postgres test skip tanpa DSN).
- `go vet ./...` ✅
- `go build ./...` ✅
- `gofmt -l .` (di luar `vendor/`) ✅ bersih.
- `cd dashboard && npx tsc --noEmit` ✅
- `cd dashboard && npm run build` ✅ (`vite build`, 32 modul).
- `bash -n` untuk seluruh `scripts/*.sh`, `arvedeploy-certbot`, `arvedeploy-runtime`, `arvedeploy-build` ✅
- `bash scripts/install.sh --dry-run --domain panel.example.com --admin-email ci@example.com` ✅ tidak mengubah host.
- `bash scripts/install.sh --dry-run --skip-toolchain ...` ✅
- PostgreSQL 14 sementara (`/tmp`, port 55432):
  - `TestPostgresMigrationsFromEmptyAndUpgrade` ✅
  - `TestPostgresTenantScoping` ✅
  - `TestPostgresSessionPersistence` ✅
  - `TestPostgresGitHubConnection` ✅
  - `TestPostgresJobLeaseAndRecovery` ✅
  - `TestPostgresSetActiveReleaseIsAtomic` ✅
  - `TestPostgresDatabaseFailureIsReported` ✅

Test yang gagal saat pertama dijalankan (lalu diperbaiki):
- FK `release_id` kosong → diperbaiki.
- Recovery lease di-rollback → diperbaiki.
- Versi migrasi 004 tidak tercatat → diperbaiki.
- Asumsi test job queue salah (job project lain boleh diambil) → test diperbaiki, bukan validasi dilemahkan.

---

## 6. Test yang belum dijalankan

- **Host E2E** di VM staging bersih:
  - aktivasi `DynamicUser`, group per project, `ReadOnlyPaths`, cgroup `MemoryMax/CPUQuota/TasksMax`;
  - `nginx -t` + reload nyata dengan include dir baru;
  - certbot issuance/renewal nyata;
  - sudo boundary sebagai user `arvedeploy`;
  - reboot server dan pemulihan runtime;
  - deploy/rollback `react-static` dan `go-binary` end-to-end.
- **Benchmark 1 vCPU / 2 GB**: belum dijalankan. Tidak dijalankan di host produksi.
- **Zero-downtime di bawah traffic nyata**: belum diuji; tidak diklaim.
- **Backup/restore PostgreSQL otomatis**: belum diuji end-to-end (script ada, bukan bagian test ini).
- **GitHub nyata/private repo/token rotation**: tidak ada kredensial nyata.
- **Docker Compose validation**: daemon Docker tidak dapat diakses di lingkungan ini.

---

## 7. Hasil benchmark resource

**Belum ada benchmark.** Lingkungan ini bukan VM staging 1 vCPU/2 GB dan tidak boleh menjalankan benchmark di host produksi. Yang dapat dipastikan dari kode:

- Build: `MemoryMax=1G`, `MemorySwapMax=0`, `CPUQuota=200%`, `TasksMax=256`, `RuntimeMaxSec=1200`.
- Runtime native: `MemoryMax=256M`, `CPUQuota=80%`, `TasksMax=64`.
- Worker memproses job secara serial (satu loop), sehingga default efektif satu build/deploy aktif.
- Admission control menolak deployment jika free disk < 2 GiB atau free memory di bawah kebutuhan preset.
- Retention default 3 release/project (dapat dikonfigurasi 1–10), log runtime dirotasi pada 10 MiB.

Angka “berapa aplikasi dapat berjalan” **tidak** diklaim sampai benchmark staging dilakukan.

---

## 8. Risiko tersisa

1. **Host E2E belum ada** — semua perilaku systemd/nginx/certbot/sudo masih berdasarkan unit test dan pembacaan kode.
2. **Build isolation parsial** — build masih memakai user bersama `arvedeploy-apps`; worker serial dan workspace `0750` mengurangi risiko, tetapi bukan isolasi per build.
3. **Queue tidak dibatasi** — jumlah job `pending` tidak memiliki batas eksplisit.
4. **`BuildConcurrency`/`ApplyConcurrency`** belum menjadi gate nyata; nilai hanya dilaporkan.
5. **Pembacaan expiry sertifikat** oleh worker dapat gagal karena permission `/etc/letsencrypt`; perlu helper/ACL.
6. **Zero-downtime** belum terbukti; release lama dihentikan setelah release baru sehat, tetapi belum diuji dengan beban.
7. **Static release bersifat world-readable** (aset publik). Native release privat per project.
8. **Perubahan belum di-commit/push/merge** sesuai instruksi.

---

## 9. Rekomendasi staging dan produksi

### Sebelum staging
- Commit perubahan di branch terpisah dan jalankan CI (termasuk job `postgres-integration`).
- Siapkan VM staging bersih Ubuntu 22.04/24.04, 1 vCPU/2 GB/40 GB.

### Di staging (wajib)
1. Install dari nol dan upgrade dari versi sebelumnya; verifikasi idempotensi dan backup config.
2. Deploy `react-static` dan `go-binary` dari GitHub; uji build gagal, artifact invalid, port bentrok, health check gagal, nginx menolak config, dan rollback.
3. Verifikasi sebagai user `arvedeploy` bahwa helper menolak argumen di luar allowlist dan aplikasi tidak dapat membaca `/etc/arvedeploy/arvedeploy.env` atau release project lain.
4. Verifikasi `systemctl show` untuk `DynamicUser`, `SupplementaryGroups`, `ReadOnlyPaths`, `ReadWritePaths`, dan cgroup limit.
5. Reboot server; pastikan aplikasi aktif pulih dan state/cache tetap ada.
6. Uji certbot issuance/renewal dan reload Nginx.
7. Jalankan benchmark resource dan traffic test; catat RAM/CPU/disk/waktu build.

### Sebelum produksi
- Selesaikan temuan staging di atas.
- Putuskan apakah build isolation per project dan queue bound perlu diimplementasikan sebelum multi-tenant hostile.
- Pastikan backup/restore dan prosedur rollback database diuji.
- Jangan mengklaim zero-downtime tanpa bukti traffic nyata.

---

## 10. Keputusan akhir

| Aspek | Status |
|---|---|
| Isolasi identitas per aplikasi | **Implemented + unit-tested**; host E2E belum |
| Release immutable | **Implemented + unit-tested**; host E2E belum |
| Nginx/Certbot privilege separation | **Implemented + unit-tested**; host E2E belum |
| PostgreSQL integration | **Implemented + integration-tested** (PostgreSQL 14 sementara) |
| Migrasi dari kosong + upgrade | **Integration-tested** |
| Deployment/rollback E2E | **Not host-tested** |
| Resource limit | **Implemented**; benchmark belum |
| Installer dry-run | **Tested** (tidak mengubah host) |
| Uninstaller tidak menghapus data | **Implemented**; host E2E belum |
| Dokumentasi | **Disinkronkan** |
| Test dilemahkan | **Tidak ada** |

**Kesimpulan:** fondasi P0 sudah diperbaiki dan diverifikasi dengan unit + integration test. Langkah berikutnya wajib staging E2E dan benchmark sebelum menyatakan production-ready.
