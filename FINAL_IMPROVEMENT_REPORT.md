# FINAL IMPROVEMENT REPORT — ARVEDEPLOY

Tanggal: 2026-12-06

Branch: `main` (semua perubahan **belum di-commit**)

Lingkungan: workspace lokal Linux Mint 21.3, Go toolchain lokal, PostgreSQL 14 sementara di `/tmp/opencode/pgtest` (port 55432).

Batasan yang dipatuhi: tidak ada akses ke VPS/host produksi; tidak ada installer, migration, deployment, restart service, atau perubahan Nginx/PostgreSQL/firewall/domain/systemd yang dijalankan di host nyata; tidak ada commit, push, merge, reset, atau clean.

---

## 1. Ringkasan kondisi awal

ARVEDEPLOY sudah memiliki struktur yang cukup lengkap: API Go, worker, dashboard React, PostgreSQL store, migration, helper build/runtime/certbot, installer, uninstaller, systemd unit, dan dokumentasi. Baseline unit test, `go vet`, dan `go build` lulus sebelum hardening. Namun audit menemukan beberapa masalah yang tidak terlihat dari unit test karena memory store menyembunyikan perilaku PostgreSQL nyata.

Kondisi awal yang paling berisiko:

1. **Isolasi aplikasi lemah.** Semua aplikasi native memakai user `arvedeploy-apps` dan group yang sama. Satu aplikasi dapat membaca source/release aplikasi lain.
2. **Release dapat ditulis saat runtime.** Unit systemd memakai `ReadWritePaths=<release>`, sehingga aplikasi dapat mengubah executable/source-nya sendiri.
3. **Worker terlalu berkuasa atas host.** Worker memiliki akses tulis ke seluruh `/etc/nginx`, `/etc/letsencrypt`, `/var/lib/letsencrypt`, `/var/www/certbot`, dan `/var/log/letsencrypt`.
4. **Bug PostgreSQL nyata.** `release_id=''` ditulis ke kolom FK nullable, `AcquireNextJob` me-rollback recovery lease saat tidak ada kandidat, dan migration 004 tidak mencatat versi 4.
5. **Static release berpotensi 403.** Parent directory `0750` membuat `www-data` tidak dapat menembus ke aset static.
6. **Preset yang belum didukung diterima terlalu awal.** API pembuatan project dan manifest artifact menerima `go-container`, `nextjs-node`, dan `go-react-embedded`, lalu baru gagal saat deploy.
7. **Body upload artifact tidak dibatasi secara total.** `ParseMultipartForm` membatasi memori, tetapi tidak membatasi seluruh body request; field manifest dapat membengkak sampai batas artifact.

Status akhir: **staging-ready dengan syarat, belum production-ready.** Implementasi dan unit/integration test lulus, tetapi host E2E, benchmark 1 vCPU/2 GB, dan pembuktian zero-downtime belum dilakukan.

---

## 2. Temuan berdasarkan prioritas

| Prioritas | Temuan | Dampak | Status |
|---|---|---|---|
| **P0** | Shared UID/group `arvedeploy-apps` untuk semua aplikasi native | Aplikasi A dapat membaca release/secret aplikasi B | **Diperbaiki**: `DynamicUser=yes` + group per project `arvedeploy-app-<key>` |
| **P0** | `ReadWritePaths=<release>` | Aplikasi dapat memodifikasi executable/source sendiri | **Diperbaiki**: release `ReadOnlyPaths`; state/cache terpisah |
| **P0** | Worker dapat menulis seluruh `/etc/nginx` dan path Let's Encrypt | Kompromi worker = kompromi konfigurasi host/SSL | **Diperbaiki**: tulis hanya `/etc/nginx/arvedeploy.d`; certbot via wrapper root |
| **P0** | `release_id=''` pada FK nullable | Semua deployment PostgreSQL gagal `23503`; memory store menyembunyikannya | **Diperbaiki**: simpan `NULL`, baca dengan `COALESCE` |
| **P0** | `AcquireNextJob` tidak commit saat tidak ada kandidat | Recovery lease dan status `FAILED`/`dead_letter` di-rollback; job macet | **Diperbaiki**: commit recovery selalu |
| **P0** | Release static tidak traversable oleh `www-data` | Deployment `react-static` berpotensi 403 | **Diperbaiki**: `PrepareStaticRelease`, parent `0751`, aset `0755`/`0644` |
| **P1** | Migration 004 tidak menulis `schema_migrations` versi 4 | Pelacakan versi salah | **Diperbaiki** |
| **P1** | `project_id` nullable ditulis `''` dan di-scan ke `string` | FK violation notifikasi global; scan NULL error | **Diperbaiki**: `NULL` + `COALESCE` |
| **P1** | Site Nginx tanpa marker; uninstaller belum mengenal include dir baru | Risiko salah hapus/sisa konfigurasi | **Diperbaiki**: marker managed + uninstaller allowlist |
| **P1** | Preset tidak didukung diterima saat create project/manifest | Project dibuat lalu gagal jauh di worker; UX dan resource terbuang | **Diperbaiki**: `RuntimePreset.Supported()` dipakai di API dan validator manifest |
| **P1** | Body upload artifact tidak dibatasi total; manifest tanpa batas | Klien terautentikasi dapat memaksa parser memakai memori/disk besar | **Diperbaiki**: `MaxBytesReader`, manifest 64 KiB, `maxMultipartMemory` 8 MiB, cleanup temp file |
| **P1** | Dokumentasi masih menyebut shared user, `sites-enabled`, release writable | Operator salah memahami model keamanan | **Diperbaiki** di README dan docs |
| **P2** | Build masih memakai user bersama `arvedeploy-apps` | Build paralel berpotensi saling baca workspace | **Mitigasi**: worker serial, workspace `0750`; belum isolasi per build |
| **P2** | `ARVEDEPLOY_BUILD_CONCURRENCY` hanya informatif; queue pending tidak dibatasi | Queue dapat tumbuh; concurrency bukan gate nyata | **Belum diperbaiki**, terdokumentasi |
| **P2** | Worker membaca expiry cert dari `/etc/letsencrypt/live` (`0700 root`) | Status expiry dapat gagal (fail-closed) | **Belum diperbaiki**, perlu helper/ACL read-only |
| **P2** | Zero-downtime belum dibuktikan dengan traffic nyata | Klaim zero-downtime tidak boleh dibuat | **Dilaporkan**, tidak diklaim |
| **P3** | Rate limiter in-memory; satu instance control plane | Tidak cocok untuk multi-instance | **Diketahui**, di luar scope hardening ini |
| **P3** | Backup/restore belum diuji end-to-end | Keandalan recovery belum terbukti | **Diketahui**, prosedur disediakan |

Tidak ada P0 yang diketahui dibiarkan tanpa mitigasi atau dokumentasi risiko.

---

## 3. Perubahan yang benar-benar dilakukan

### 3.1 Isolasi runtime per aplikasi (P0)

- `scripts/arvedeploy-runtime`
  - `DynamicUser=yes` memberi UID transient per unit.
  - Group per project `arvedeploy-app-<key>` (maks. 31 karakter) dibuat oleh helper sebagai root.
  - `SupplementaryGroups=<group project>`; group bersama `arvedeploy-apps` tidak lagi dipakai untuk runtime.
  - Release di-`chgrp` ke group project; direktori `0750`, file `0640`, executable `0750`.
  - Parent `/var/lib/arvedeploy` dan `/releases` traversable (`o+x`) tetapi tidak listable.
  - `ReadOnlyPaths=<release>`.
  - `ReadWritePaths=/var/lib/arvedeploy/apps/<key> /var/cache/arvedeploy/apps/<key>`.
  - State/cache per project dimiliki `root:<group project>` mode `0770`.
  - `HOME` dan `XDG_CACHE_HOME` diarahkan ke state/cache per project.

- `backend/internal/runtime/process.go`
  - `systemdEnv` menghapus `HOME` dari `EnvironmentFile` agar tidak menimpa `HOME` yang diset helper.

- `backend/internal/runtime/manager.go`
  - `appKey`/`appGroup` deterministik dan harus sama dengan helper.
  - `RenderSystemdUnit` memakai group/state/cache per project dan tidak menulis `ReadWritePaths=<release>`.

### 3.2 Immutable release dan static serving (P0)

- `PrepareStaticRelease` membuat release static `0755`/`0644`, project dir `0751`, parent traversable, dan menolak symlink.
- `SwitchStaticSymlink` memanggil `PrepareStaticRelease` sebelum symlink atomik.
- Native release tetap privat per project. Static release sengaja world-readable karena aset publik disajikan Nginx.

### 3.3 Privilege separation Nginx/Certbot (P0)

- Default `NginxSitesDir` menjadi `/etc/nginx/arvedeploy.d`.
- Site Nginx diawali marker `# Managed by ARVEDEPLOY. Do not edit by hand.`
- Unit API/worker hanya mendapat `ReadWritePaths` ke `/var/lib/arvedeploy`, `/var/log/arvedeploy`, `/run/arvedeploy`, dan `/etc/nginx/arvedeploy.d`.
- Installer membuat `/etc/nginx/arvedeploy.d` (owner `arvedeploy`, `0750`), menambahkan include `/etc/nginx/conf.d/arvedeploy-sites.conf`, dan memigrasikan `proj_[0-9a-f]*.conf` reguler dari `sites-enabled`.
- Certbot wrapper tetap allowlist, validasi domain/email, fixed binary, dan menulis sebagai root.
- Uninstaller hanya menghapus vhost/include/site `proj_*.conf` milik ARVEDEPLOY, menjalankan `nginx -t`, dan mempertahankan data/DB.

### 3.4 PostgreSQL (P0)

- `postgres_integration_test.go` baru: 7 test, setiap test memakai schema sendiri dan menghapusnya.
- `release_id`/`project_id` kosong disimpan `NULL`; SELECT memakai `COALESCE`.
- `AcquireNextJob` selalu commit recovery lease.
- Migration `004` mencatat versi 4.
- CI job `postgres-integration` dengan PostgreSQL 16.

### 3.5 Validasi preset dan upload artifact (P1)

- `models.RuntimePreset.Supported()` baru; hanya `react-static` dan `go-binary`.
- `handleCreateProject` menolak preset tidak didukung dengan `400`.
- `artifact.ParseAndValidateManifest` menolak preset tidak didukung dengan `ErrInvalidManifest`.
- `handleUploadArtifact` membungkus body dengan `http.MaxBytesReader`, membatasi manifest 64 KiB sebelum parsing, memakai `maxMultipartMemory` 8 MiB agar upload besar tumpah ke temp file, dan memanggil `MultipartForm.RemoveAll()` untuk membersihkan temp file.
- Test regresi ditambahkan untuk API dan manifest.

### 3.6 Dokumentasi

- `README.md`, `SECURITY_REVIEW.md`, `IMPROVEMENT_REPORT.md`, `IMPLEMENTATION_STATUS.md`, `TEST_REPORT.md`.
- `docs/SECURITY.md`, `docs/INSTALL.md`, `docs/DEPLOYMENT.md`, `docs/ARCHITECTURE.md`.
- Baru: `INSTALLATION.md`, `docs/UPGRADE.md`, `docs/BACKUP_RESTORE.md`; README dan sidebar diperbarui.

---

## 4. File yang diubah

Backend:

- `backend/internal/api/server.go`
- `backend/internal/api/github_test.go`
- `backend/internal/artifact/validator.go`
- `backend/internal/artifact/validator_test.go`
- `backend/internal/config/config.go`
- `backend/internal/models/models.go`
- `backend/internal/nginx/manager.go`
- `backend/internal/runtime/manager.go`
- `backend/internal/runtime/manager_test.go`
- `backend/internal/runtime/process.go`
- `backend/internal/runtime/process_test.go`
- `backend/internal/runtime/systemd_helper_test.go`
- `backend/internal/store/postgres_store.go`
- `backend/internal/store/postgres_integration_test.go` (baru)

Deploy, script, migration, CI:

- `deploy/nginx/arvedeploy.conf.tmpl`
- `deploy/systemd/arvedeploy-api.service`
- `deploy/systemd/arvedeploy-worker.service`
- `scripts/arvedeploy-runtime`
- `scripts/install.sh`
- `scripts/uninstall.sh`
- `migrations/004_source_build.sql`
- `.github/workflows/ci-cd.yml`

Dokumentasi:

- `README.md`
- `SECURITY_REVIEW.md`
- `IMPROVEMENT_REPORT.md`
- `IMPLEMENTATION_STATUS.md`
- `TEST_REPORT.md`
- `docs/SECURITY.md`
- `docs/INSTALL.md`
- `docs/DEPLOYMENT.md`
- `docs/ARCHITECTURE.md`
- `docs/_sidebar.md`
- `INSTALLATION.md` (baru)
- `docs/UPGRADE.md` (baru)
- `docs/BACKUP_RESTORE.md` (baru)
- `FINAL_IMPROVEMENT_REPORT.md` (baru, dokumen ini)

Tidak ada file pengguna, data, database, atau perubahan Git yang dihapus.

---

## 5. Risiko yang sudah diperbaiki

| Risiko | Bukti implementasi | Bukti test |
|---|---|---|
| Aplikasi A membaca release B | `DynamicUser`, group per project, release `0750`, parent non-listable | Assertion unit systemd/helper |
| Aplikasi menulis release sendiri | `ReadOnlyPaths`, tanpa `ReadWritePaths=<release>` | Assertion unit |
| Worker mengubah config host/SSL | Tulis hanya `/etc/nginx/arvedeploy.d`; certbot wrapper | Unit + review sudoers/unit |
| Deployment PostgreSQL gagal karena FK | `NULL` untuk release kosong | `TestPostgresTenantScoping` |
| Job macet setelah worker crash | Commit recovery lease | `TestPostgresJobLeaseAndRecovery` |
| Migration tidak tercatat | Versi 4 di `schema_migrations` | `TestPostgresMigrationsFromEmptyAndUpgrade` |
| Static release 403 | `PrepareStaticRelease` | Unit test runtime |
| Preset tidak didukung lolos create/manifest | `Supported()` di API dan validator | Test API + validator |
| Upload artifact memaksa parser besar | `MaxBytesReader` + batas manifest | Build/test API |
| Salah hapus config Nginx saat uninstall | Marker + allowlist `proj_*.conf` | Review script + shell syntax |

---

## 6. Risiko yang masih tersisa

1. **Host E2E belum dijalankan.** Aktivasi `DynamicUser`, `SupplementaryGroups`, `ReadOnlyPaths`, cgroup, reload Nginx, certbot, sudo boundary, dan reboot belum dibuktikan di VM nyata.
2. **Build isolation parsial.** Build masih memakai user bersama `arvedeploy-apps`. Worker serial dan workspace `0750` mengurangi risiko, tetapi bukan isolasi per build/VM.
3. **Queue belum dibatasi.** Jumlah job `pending` tidak memiliki batas eksplisit.
4. **`BuildConcurrency`/`ApplyConcurrency` belum menjadi gate.** Nilai hanya dilaporkan; worker memproses job secara serial.
5. **Cert expiry** dapat gagal dibaca worker karena permission `/etc/letsencrypt/live`; perlu helper read-only/ACL.
6. **Zero-downtime belum terbukti.** Release lama dihentikan setelah release baru sehat, tetapi belum diuji dengan traffic nyata dan koneksi panjang.
7. **Static release world-readable.** Ini disengaja untuk aset publik; jangan menaruh secret di release static.
8. **Backup/restore belum diuji end-to-end.** Script tersedia dan didokumentasikan, tetapi restore nyata belum dijalankan.
9. **GitHub App belum tersedia.** Integrasi masih token PAT/installation token manual; belum ada OAuth/GitHub App flow otomatis.
10. **Rate limiter in-memory.** Satu instance control plane per server; belum cocok untuk multi-instance.
11. **Semua perubahan belum di-commit/push.** Sesuai instruksi; jangan menganggap perubahan ini sudah masuk remote.

---

## 7. Hasil tes dengan command dan output ringkas

Semua tes dijalankan di workspace lokal. Tidak ada tes yang diarahkan ke host produksi.

### 7.1 Backend

```bash
cd backend
gofmt -l .
go vet ./...
go build ./...
go test -count=1 ./...
go test -race ./...
```

Hasil:

- `gofmt -l .` — tidak ada output (bersih di luar `vendor/`).
- `go vet ./...` — lulus.
- `go build ./...` — lulus.
- `go test ./...` — semua paket lulus.
- `go test -race ./...` — semua paket lulus, termasuk `internal/api` (~62 s) dan `internal/crypto` (~47 s).

Paket lulus: `cmd/arvedeploy-api`, `cmd/arvedeploy-worker`, `internal/acme`, `internal/api`, `internal/artifact`, `internal/build`, `internal/config`, `internal/crypto`, `internal/nginx`, `internal/rbac`, `internal/runtime`, `internal/store`, `internal/traffic`, `internal/worker`. Tidak ada test file di `internal/admission`, `internal/github`, `internal/models` (bukan kegagalan).

### 7.2 PostgreSQL integration

Cluster sementara PostgreSQL 14:

```bash
/usr/lib/postgresql/14/bin/initdb -D /tmp/opencode/pgtest/data -U postgres --auth=trust
/usr/lib/postgresql/14/bin/pg_ctl -D /tmp/opencode/pgtest/data \
  -o "-p 55432 -k /tmp/opencode/pgtest -c listen_addresses=127.0.0.1" start
createdb -h 127.0.0.1 -p 55432 -U postgres arvedeploy_test

cd backend
ARVEDEPLOY_TEST_POSTGRES_DSN='postgres://postgres@127.0.0.1:55432/arvedeploy_test?sslmode=disable' \
  go test -count=1 -v -run 'TestPostgres' ./internal/store/
```

Hasil: **7/7 PASS**

- `TestPostgresMigrationsFromEmptyAndUpgrade`
- `TestPostgresTenantScoping`
- `TestPostgresSessionPersistence`
- `TestPostgresGitHubConnection`
- `TestPostgresJobLeaseAndRecovery`
- `TestPostgresSetActiveReleaseIsAtomic`
- `TestPostgresDatabaseFailureIsReported`

Cluster dihentikan dan `/tmp/opencode/pgtest` dihapus setelah tes.

### 7.3 Frontend

```bash
cd dashboard
npx tsc --noEmit
npm run build
```

Hasil: typecheck lulus; Vite build lulus (32 modul). Output terukur:

- `dist/index.html` 0.41 kB (gzip 0.29 kB)
- `dist/assets/index-*.css` 2.52 kB (gzip 1.01 kB)
- `dist/assets/index-*.js` 157.40 kB (gzip 49.94 kB)
- Total `dashboard/dist` 172 KiB

### 7.4 Script dan installer

```bash
for f in scripts/*.sh; do bash -n "$f"; done
for f in scripts/arvedeploy-runtime scripts/arvedeploy-build scripts/arvedeploy-certbot; do sh -n "$f"; done
bash scripts/install.sh --dry-run --domain panel.example.com \
  --admin-email admin@example.com --acme-email admin@example.com --non-interactive
```

Hasil: seluruh sintaks lulus. Dry-run menampilkan OS, disk, status Nginx/PostgreSQL, port terpakai, unit lama, dan rencana perubahan, lalu keluar tanpa mengubah host.

### 7.5 Test regresi baru

- `TestParseAndValidateManifestRejectsUnsupportedPreset` — `react-static`/`go-binary` diterima; `go-container`, `nextjs-node`, `go-react-embedded` ditolak dengan `ErrInvalidManifest`.
- `TestProjectBuildSettingsValidation` — API menolak ketiga preset tidak didukung saat create project.
- Test isolasi runtime — `DynamicUser`, group per project, release read-only, tidak ada `StateDirectory`/`CacheDirectory`, dan `HOME` tidak ditimpa.

### 7.6 Test yang gagal saat pertama dijalankan lalu diperbaiki

| Test | Kegagalan | Perbaikan |
|---|---|---|
| `TestPostgresTenantScoping` | `release_id=''` melanggar FK | `NULL` untuk release kosong |
| `TestPostgresMigrationsFromEmptyAndUpgrade` | Versi 4 tidak tercatat | `INSERT schema_migrations (4)` |
| `TestPostgresJobLeaseAndRecovery` | Deployment tetap `QUEUED` setelah lease habis | Commit recovery walau tidak ada job |
| `TestPostgresJobLeaseAndRecovery` (asumsi test) | Test mengira job project lain tidak boleh diambil | Test diperbaiki agar sesuai queue yang benar |

Tidak ada test yang dihapus atau validasi yang dilemahkan.

---

## 8. Tes NOT TESTED dan alasannya

| Tes | Status | Alasan | Cara menjalankan di staging |
|---|---|---|---|
| Host E2E systemd/cgroup | **NOT TESTED** | Tidak ada VM staging terisolasi; aturan melarang mengubah host produksi | Install di VM bersih, lalu `systemctl show` dan uji batas resource |
| `nginx -t` + reload dengan include dir baru | **NOT TESTED** | Host lokal tidak menjalankan Nginx untuk ARVEDEPLOY | Install di staging, cek `nginx -t`, reload, dan akses domain |
| Certbot issuance/renewal via wrapper sudo | **NOT TESTED** | Butuh domain/DNS nyata dan root | Arahkan domain staging, jalankan issuance dan `certbot renew --dry-run` |
| Sudo boundary sebagai `arvedeploy` | **NOT TESTED** | Butuh user/helper terpasang di host | Uji argumen valid dan invalid sebagai user `arvedeploy` |
| Reboot dan pemulihan runtime | **NOT TESTED** | Tidak boleh reboot host kerja | Reboot VM staging, cek service dan aplikasi aktif |
| Deploy/rollback `react-static` dan `go-binary` E2E | **NOT TESTED** | Butuh host, Nginx, systemd, dan repo nyata | Deploy dua preset, uji health gagal, rollback |
| Benchmark 1 vCPU/2 GB | **NOT TESTED** | Host ini bukan baseline dan benchmark berat tidak dijalankan | Jalankan benchmark reproducible di VM staging |
| Zero-downtime dengan traffic nyata | **NOT TESTED** | Butuh load generator dan koneksi nyata | Jalankan traffic test saat deploy/rollback |
| GitHub private repo + token rotation | **NOT TESTED** | Tidak ada kredensial nyata | Hubungkan repo privat staging, rotasi token, deploy |
| Docker Compose validation | **NOT TESTED** | Docker daemon tidak dapat diakses | `docker compose config` di environment dengan daemon |
| Backup/restore end-to-end | **NOT TESTED** | Belum dijalankan pada host dengan data | Backup staging, restore, verifikasi login/project |
| Installer/uninstaller di VM bersih | **NOT TESTED** | Hanya dry-run yang aman dijalankan | Install, uninstall, cek data dipertahankan, install ulang |
| Upgrade dari versi lama | **NOT TESTED** | Tidak ada instalasi lama | Install versi lama, upgrade, verifikasi migration/data |

---

## 9. Kebutuhan staging dan prosedur validasi host

### 9.1 Kebutuhan minimum

- VM Ubuntu Server 22.04 atau 24.04, 1 vCPU, RAM 2 GB, disk 40 GB.
- Akses root/sudo, snapshot sebelum setiap skenario.
- Dua domain staging (dashboard dan aplikasi) dengan DNS ke VM.
- Repo GitHub staging (publik dan privat) dengan token terbatas.
- Load generator ringan (mis. `hey`/`wrk`) untuk uji traffic.
- Akses konsol/serial untuk pemulihan setelah reboot.

### 9.2 Urutan validasi

1. **Install bersih.** Jalankan installer, verifikasi `systemctl status`, `healthz`, login owner, dan tidak ada secret di log.
2. **Isolasi runtime.** Deploy dua aplikasi `go-binary`. Sebagai user aplikasi A, coba baca release B dan `/etc/arvedeploy/arvedeploy.env`; harus ditolak. Cek `systemctl show` untuk `DynamicUser`, `SupplementaryGroups`, `ReadOnlyPaths`, `ReadWritePaths`, `MemoryMax`, `CPUQuota`, `TasksMax`.
3. **Static serving.** Deploy `react-static`, pastikan aset 200 dari domain, bukan 403.
4. **Helper boundary.** Sebagai `arvedeploy`, uji `sudo -n /usr/local/sbin/arvedeploy-runtime` dengan argumen valid/invalid, path traversal, unit name asing, dan argumen tambahan. Semua yang di luar allowlist harus ditolak.
5. **Nginx.** Tambah domain, cek `nginx -t`, reload, dan pastikan config baru tidak merusak vhost lain. Uji domain yang sudah diklaim project lain.
6. **Certbot.** Terbitkan sertifikat, cek renewal `--dry-run`, dan pastikan wrapper menolak domain/opsi tidak valid.
7. **Kegagalan deploy.** Buat build gagal, artifact digest salah, manifest preset salah, health check gagal, dan port bentrok. Release aktif harus tetap melayani traffic.
8. **Rollback.** Rollback ke release sebelumnya dan verifikasi traffic kembali.
9. **Reboot.** Reboot VM; pastikan API, worker, Nginx, dan aplikasi aktif pulih; state/cache tetap ada.
10. **Resource.** Ukur RSS API/worker, RSS aplikasi idle, CPU saat idle/build/deploy, disk release, dan durasi build. Jalankan minimal 3 kali.
11. **Traffic.** Jalankan load ringan saat deploy dan rollback; catat error rate, latency, dan downtime. Jangan klaim zero-downtime sebelum hasilnya bersih.
12. **Backup/restore.** Backup, hapus/rusak data di staging, restore, verifikasi login/project/secret.
13. **Upgrade/uninstall.** Install versi lama, upgrade, uninstall default (data tetap), lalu `--purge-data` di staging.

### 9.3 Perintah verifikasi contoh

```bash
systemctl show 'arvedeploy-app-*' -p DynamicUser -p SupplementaryGroups \
  -p ReadOnlyPaths -p ReadWritePaths -p MemoryMax -p CPUQuota -p TasksMax

sudo -u arvedeploy sudo -n /usr/local/sbin/arvedeploy-runtime start ../../etc/passwd x
sudo -u arvedeploy cat /etc/arvedeploy/arvedeploy.env

sudo nginx -t && sudo systemctl reload nginx
sudo certbot renew --dry-run

sudo journalctl -u arvedeploy-api -u arvedeploy-worker --since "15 min ago"
```

---

## 10. Estimasi resource berdasarkan hasil ukur nyata

Yang **benar-benar diukur** di workspace ini:

| Item | Hasil ukur |
|---|---|
| Binary API (`CGO_ENABLED=0`, `-trimpath`) | 18 MiB |
| Binary worker (`CGO_ENABLED=0`, `-trimpath`) | 18 MiB |
| Dashboard `dist` total | 172 KiB |
| Dashboard JS | 157.40 kB (49.94 kB gzip) |
| Dashboard CSS | 2.52 kB (1.01 kB gzip) |
| Dashboard `index.html` | 0.41 kB (0.29 kB gzip) |

Yang **belum diukur** dan tidak diklaim:

- RSS API/worker saat idle dan saat melayani request.
- RSS aplikasi `go-binary`/`react-static` per instance.
- CPU idle, CPU saat build, dan CPU saat deploy.
- Waktu build `react-static` dan `go-binary` dari repo nyata.
- Disk footprint PostgreSQL, release, log, dan cache setelah pemakaian nyata.
- Jumlah aplikasi yang dapat berjalan pada 1 vCPU/2 GB.

Batas yang dikonfigurasi (bukan hasil ukur konsumsi):

- Build: `MemoryMax=1G`, `MemorySwapMax=0`, `CPUQuota=200%`, `TasksMax=256`, `RuntimeMaxSec=1200`.
- Runtime native: `MemoryMax=256M`, `CPUQuota=80%`, `TasksMax=64`.
- Admission: menolak deployment jika free disk di bawah ambang dan free memory di bawah kebutuhan preset.
- Retention default 3 release/project; log runtime dirotasi pada 10 MiB.

Kesimpulan resource: dari ukuran artifact, control plane cukup ringan untuk disk 40 GB. Namun **tidak ada estimasi RAM/CPU yang jujur** sampai benchmark staging dijalankan.

---

## 11. Checklist sebelum production

- [ ] Semua perubahan di-commit di branch terpisah dan CI hijau, termasuk `postgres-integration`.
- [ ] Installer diuji di VM Ubuntu 22.04/24.04 bersih, bukan hanya dry-run.
- [ ] Upgrade dari versi lama diuji dengan data dan vhost existing.
- [ ] Uninstall default mempertahankan data; `--purge-data` hanya menghapus path ARVEDEPLOY setelah konfirmasi.
- [ ] `DynamicUser`, group per project, `ReadOnlyPaths`, `ReadWritePaths`, dan cgroup terverifikasi via `systemctl show`.
- [ ] Aplikasi tidak dapat membaca secret control plane atau release project lain.
- [ ] Helper runtime/build/certbot menolak argumen di luar allowlist.
- [ ] Nginx config baru tidak merusak vhost lain; `nginx -t` sebelum reload.
- [ ] Certbot issuance dan renewal berhasil; wrapper menolak input tidak valid.
- [ ] Deploy sukses, build gagal, artifact invalid, health gagal, dan rollback diuji.
- [ ] Release aktif tetap melayani traffic saat deploy/rollback gagal.
- [ ] Reboot VM dan pemulihan runtime terverifikasi.
- [ ] Backup/restore end-to-end terverifikasi; passphrase dan lokasi backup aman.
- [ ] Benchmark 1 vCPU/2 GB dijalankan dan hasilnya dicatat.
- [ ] Traffic test dijalankan; zero-downtime hanya diklaim jika terbukti.
- [ ] Monitoring, log retention, dan disk alert aktif.
- [ ] GitHub token/private repo diuji; token tidak muncul di log/command line.
- [ ] Dokumentasi sesuai implementasi dan known risk diterima operator.
- [ ] Rencana rollback control plane dan database disetujui.

Jika salah satu item host E2E belum selesai, status tetap **belum production-ready**.

---

## 12. Rekomendasi langkah selanjutnya

1. **Commit perubahan di branch terpisah** (bukan `main` produksi), lalu jalankan CI lengkap. Jangan push ke remote produksi tanpa review.
2. **Siapkan VM staging 1 vCPU/2 GB** dan jalankan urutan validasi di bagian 9. Simpan snapshot sebelum setiap skenario.
3. **Prioritaskan empat eksperimen host:** isolasi runtime, sudo boundary, Nginx include/reload, dan certbot. Ini adalah area yang paling bergantung pada perilaku host dan paling berisiko.
4. **Uji kegagalan, bukan hanya happy path:** build gagal, health gagal, port bentrok, artifact invalid, nginx config invalid, reboot, dan restore.
5. **Ukur resource nyata** (RSS/CPU/disk/build duration) dan gunakan hasilnya untuk menetapkan batas jumlah aplikasi serta concurrency.
6. **Putuskan apakah build isolation per project dan queue bound** perlu sebelum multi-tenant hostile. Jika ya, implementasikan sebelum produksi.
7. **Tambahkan helper read-only atau ACL** untuk pembacaan expiry sertifikat agar status SSL tidak fail-closed tanpa alasan.
8. **Uji backup/restore dan upgrade** di staging; dokumentasikan hasilnya di `TEST_REPORT.md`.
9. **Jangan mengklaim production-ready atau zero-downtime** sampai host E2E, benchmark, dan traffic test benar-benar selesai.

---

## Status akhir

| Aspek | Status |
|---|---|
| Isolasi identitas per aplikasi | **Implemented + unit-tested**; host E2E belum |
| Release immutable | **Implemented + unit-tested**; host E2E belum |
| Privilege separation Nginx/Certbot | **Implemented + unit-tested**; host E2E belum |
| PostgreSQL integration | **Implemented + 7/7 integration-tested** (PostgreSQL 14 sementara) |
| Migration dari kosong + upgrade | **Integration-tested** |
| Validasi preset didukung | **Implemented + unit-tested** |
| Batas upload artifact/manifest | **Implemented**; test API/build lulus |
| Deployment/rollback E2E | **NOT host-tested** |
| Resource limit | **Implemented**; benchmark belum |
| Installer dry-run | **Tested** (tidak mengubah host) |
| Uninstaller tidak menghapus data | **Implemented**; host E2E belum |
| Backup/restore | **Script + dokumentasi**; E2E belum |
| Dokumentasi | **Disinkronkan** |
| Test dilemahkan | **Tidak ada** |

**Kesimpulan:** P0 yang diketahui sudah dimitigasi dan diverifikasi dengan unit/integration test. ARVEDEPLOY layak masuk staging, tetapi **belum layak dinyatakan production-ready** tanpa host E2E, benchmark 1 vCPU/2 GB, dan pembuktian zero-downtime.
