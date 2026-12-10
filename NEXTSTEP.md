# ARVEDEPLOY — MASTER AGENT EXECUTION PLAN

> Dokumen ini adalah pedoman kerja utama Codex untuk mengembangkan ARVEDEPLOY secara bertahap. Ikuti urutan fase, acceptance criteria, dan batasan keselamatan. Jangan menganggap fitur selesai sebelum implementasi dan pengujiannya benar-benar berhasil.

## 1. Role dan tujuan

Bertindak sebagai Senior Software Architect, Go Engineer, React Engineer, DevOps Engineer, Application Security Engineer, dan QA Engineer.

Kembangkan ARVEDEPLOY menjadi **lightweight server management + GitHub deployment platform**: kemudahan pengelolaan server seperti aaPanel dan pengalaman Git-based deployment seperti Vercel.

Dua kemampuan utama:

1. **Server management:** website/app, domain, SSL, runtime, process, file, database, logs, monitoring, backup, dan restore.
2. **GitHub deployment:** koneksi GitHub, repository picker, branch selection, auto deploy melalui webhook, build logs, deployment history, health check, release management, dan rollback.

Target pengalaman pengguna:

`Login → Connect GitHub → Select Repository → Select Branch → Configure → Deploy`

Setelah terhubung, push ke branch yang dipilih harus dapat memicu deployment otomatis.

## 2. Prinsip arsitektur

Audit stack yang ada terlebih dahulu. Pertahankan komponen yang masih layak; jangan melakukan rewrite hanya demi preferensi teknologi.

Target arah arsitektur:
- Frontend: React.
- Backend: Go + Gin.
- Database internal ARVEDEPLOY: SQLite sebagai default.
- PostgreSQL/MySQL: opsional untuk aplikasi milik pengguna, bukan syarat instalasi ARVEDEPLOY.
- Reverse proxy: gunakan Nginx atau Caddy berdasarkan kondisi repository dan kebutuhan.
- Deployment native runtime sebagai default.
- Docker sebagai opsi, bukan dependency wajib.
- GitHub App untuk integrasi repository.
- Persistent job queue yang ringan dan sesuai kebutuhan.
- Desain awal single VPS, tetapi hindari keputusan yang menghalangi dukungan multi-server di masa depan.

**Pemisahan database wajib jelas:**
- Database internal ARVEDEPLOY menyimpan akun, konfigurasi, project metadata, deployment metadata, job, dan audit.
- Database aplikasi pengguna (PostgreSQL/MySQL/dll.) merupakan layanan terpisah dan hanya dipasang jika dibutuhkan project.

Jangan otomatis memasang PostgreSQL, MySQL, Redis, atau Docker saat memasang ARVEDEPLOY.

## 3. Aturan eksekusi wajib

1. Audit source code aktual sebelum mengubahnya.
2. Kerjakan pada branch `feature/arvedeploy-production-ready`; jangan menimpa pekerjaan pengguna.
3. Kerjakan fase sesuai urutan di dokumen ini.
4. Jangan melanjutkan melewati blocker P0 atau acceptance criteria fase yang belum terpenuhi.
5. Pertahankan fitur yang sudah berfungsi.
6. Hindari mockup atau dokumentasi sebagai pengganti implementasi.
7. Jangan mengklaim test, fitur, atau deployment berhasil jika belum dijalankan dan diverifikasi.
8. Setiap perubahan harus memiliki pengujian yang relevan.
9. Perbarui `IMPLEMENTATION_STATUS.md` pada setiap fase.
10. Terapkan YAGNI: sederhana, ringan, aman, mudah dipelihara.
11. Jika ada keputusan yang belum jelas, periksa pola repository terlebih dahulu dan pilih opsi paling aman serta paling sederhana. Catat asumsi penting.
12. Jangan menyimpan secret, token, password, private key, atau file `.env` ke Git.

## 4. Fase 0 — Baseline audit

Tujuan: memahami kondisi repository dan menetapkan baseline yang dapat diverifikasi.

Periksa:
- Struktur frontend/backend dan dependensi.
- Database schema, migrations, dan data access.
- Authentication, sessions, authorization, dan tenant boundaries.
- API routes, validation, error handling, dan audit.
- Installer, service files, release workflow, binary paths.
- Dockerfile/compose jika ada.
- Worker, job queue, runtime manager, deployment pipeline.
- Reverse proxy, domain, SSL, dan file permissions.
- Logging, monitoring, backup, dan restore.
- Existing tests, CI, dan dokumentasi.

Jalankan baseline tests/build yang tersedia. Verifikasi temuan audit terhadap source aktual; bedakan bug terkonfirmasi, risiko, dan hal yang belum dapat diverifikasi.

Buat/perbarui:
- `CODE_REVIEW.md`
- `ARCHITECTURE.md`
- `IMPLEMENTATION_PLAN.md`
- `IMPLEMENTATION_STATUS.md`

Acceptance criteria:
- Temuan diklasifikasikan P0/P1/P2/P3.
- Setiap temuan penting menyebut file/lokasi dan bukti.
- Baseline build/test dicatat, termasuk kegagalan yang sudah ada.
- Tersedia urutan perbaikan yang realistis.

## 5. Fase 1 — Security foundation

Audit dan implementasikan sesuai kebutuhan:
- Secure authentication dan password hashing.
- Hilangkan default credentials dan default password yang dapat ditebak.
- Secure session management; jangan mengandalkan in-memory session untuk deployment multi-instance.
- RBAC dan fondasi isolasi organization/project.
- CSRF protection untuk alur berbasis cookie.
- Rate limiting dengan batas dan lifecycle penyimpanan yang terkendali.
- Trusted proxy configuration; jangan mempercayai `X-Forwarded-For` dari sembarang client.
- Validasi konfigurasi production dan master/encryption key.
- Secret encryption dan redaction dari logs.
- Audit logging untuk aksi sensitif.
- Webhook signature verification.
- SSRF, path traversal, command injection, dan insecure file permission protection.
- Validasi input dan otorisasi pada setiap endpoint yang mengakses resource.
- Build isolation dan batas resource.

Docker daemon/socket memberikan kewenangan tinggi. Jangan mengekspos socket Docker ke aplikasi atau build yang tidak dipercaya. Jika Docker digunakan, dokumentasikan threat model dan gunakan isolasi serta privilege minimum.

Acceptance criteria:
- Tidak ada default admin credential yang diketahui publik.
- Pengguna tidak dapat membaca/mengubah resource tenant lain.
- Secret tidak muncul di response/log/error.
- Production menolak konfigurasi keamanan yang wajib tetapi tidak tersedia.
- Security tests untuk akses tanpa izin dan isolasi tenant lulus.

Buat/perbarui `SECURITY_REVIEW.md`.

## 6. Fase 2 — Core server panel

Implementasikan bertahap berdasarkan fondasi repository:
- Dashboard overview.
- CPU, RAM, disk, dan status service.
- Website/application manager.
- Domain manager.
- SSL manager.
- Runtime detection/manager.
- Process manager.
- File manager dengan pembatasan path dan permission.
- Logs viewer dengan pagination/streaming yang aman.
- Service status dan operasi yang terotorisasi.

Prinsip:
- Jangan memasang semua runtime/service otomatis.
- Tampilkan kebutuhan dan minta persetujuan sebelum instalasi atau perubahan service sistem.
- Jangan mengubah konfigurasi global tanpa backup dan konfirmasi.
- Gunakan least privilege; hindari menjalankan seluruh aplikasi sebagai root.

Acceptance criteria:
- Website/app dapat ditambahkan dan dikelola.
- Status aplikasi dapat dipantau.
- Operasi file dibatasi pada direktori yang diizinkan.
- Service yang tidak digunakan tidak dijalankan.

## 7. Fase 3 — Deployment engine

Ini adalah fitur inti. Bangun pipeline yang dapat dipulihkan dan diaudit:

`SOURCE → CHECKOUT → BUILD → VALIDATE → PREPARE RELEASE → START NEW VERSION → HEALTH CHECK → SWITCH TRAFFIC → VERIFY → SUCCESS`

Implementasikan:
- Persistent deployment queue.
- Checkout source yang aman.
- Isolated build environment.
- Build timeout, resource limits, dan concurrency limits.
- Artifact validation.
- Release directory dan retention policy.
- Shared persistent storage untuk konfigurasi/uploads yang memang perlu dipertahankan.
- Application startup dan process supervision.
- Configurable health checks.
- Atomic release/traffic switch.
- Deployment status/history.
- Failure handling dan rollback.

Struktur direktori konseptual:

```text
/var/www/<project>/
  current -> releases/<release-id>
  releases/
  shared/
  logs/
```

Aturan:
- Jangan menghentikan versi aktif sebelum versi baru siap dan lolos health check.
- Jika build/start/health check gagal, jangan aktifkan release baru.
- Rollback harus benar-benar mengembalikan traffic/runtime ke release sebelumnya, bukan hanya mengubah metadata.
- Jangan menghapus release aktif atau release rollback yang masih dibutuhkan.
- Lindungi `.env`, uploads, storage, dan file persisten.
- Tangani database migrations secara eksplisit; jangan menganggap semua migration dapat di-rollback.
- Perhatikan graceful shutdown, active connections, port allocation, dan process lifecycle.
- Jika aplikasi tidak mendukung zero downtime, tampilkan batasan dan jangan mengklaim zero downtime.

Acceptance criteria:
- Deployment sukses tanpa mematikan versi aktif selama proses build dan persiapan.
- Deployment gagal tidak merusak versi aktif.
- Health check benar-benar memengaruhi keputusan aktivasi.
- Rollback diuji terhadap runtime/traffic aktual pada environment test.
- Seluruh tahap tercatat tanpa membocorkan secret.

Buat/perbarui `DEPLOYMENT_ENGINE.md`.

## 8. Fase 4 — GitHub integration

Gunakan GitHub App sebagai integrasi utama repository. Pisahkan autentikasi akun ARVEDEPLOY dari otorisasi akses repository.

Implementasikan:
- Connect/install GitHub App.
- Repository picker.
- Public dan private repository sesuai izin installation.
- Branch selector.
- Repository metadata dan commit information.
- Webhook endpoint dengan signature verification.
- Push event detection untuk branch yang dikonfigurasi.
- Automatic dan manual deployment.
- Build/deployment logs.
- Deployment history dan status.
- Disconnect/revoke integration.

Keamanan:
- Permission minimum yang diperlukan.
- Jangan memakai satu token global untuk semua pengguna.
- Simpan token/credential terenkripsi dan batasi masa hidupnya sesuai mekanisme GitHub.
- Jangan pernah menampilkan token ke frontend atau logs.
- Validasi webhook signature, event, repository, installation, dan branch.
- Tangani webhook duplikat secara idempotent.
- Cegah pengguna mengakses repository atau installation milik pengguna lain.

Acceptance criteria:
- Pengguna dapat memilih repository tanpa memasukkan PAT secara manual.
- Private repository hanya dapat diakses jika diizinkan.
- Push ke branch yang dipilih memicu job deployment.
- Webhook duplikat tidak menghasilkan deployment ganda yang tidak terkendali.
- Akses dapat dicabut dan tidak dapat digunakan setelah revocation.

Buat/perbarui `GITHUB_INTEGRATION.md`.

## 9. Fase 5 — Runtime dan database manager

Runtime yang dapat didukung bertahap:
- Node.js.
- Go.
- PHP.
- Python.

Deteksi framework/build command boleh membantu, tetapi pengguna harus dapat meninjau dan mengubah konfigurasi sebelum deploy. Jangan mengeksekusi konfigurasi build yang tidak dipercaya di lingkungan host tanpa isolasi.

Database aplikasi pengguna:
- PostgreSQL.
- MySQL/MariaDB.

Fitur database manager jika diimplementasikan:
- Install/uninstall dengan konfirmasi.
- Create database/user.
- Permission management.
- Credential handling.
- Connection configuration.
- Backup dan restore.

Semua database tersebut opsional. Project tanpa database harus tetap dapat dideploy.

Docker:
- Opsional.
- Jangan menjadi syarat ARVEDEPLOY.
- Build dan runtime container harus memiliki batas resource, jaringan, filesystem, dan privilege yang aman.

Acceptance criteria:
- Project tanpa database dapat deploy.
- Database server hanya dipasang atas permintaan/konfirmasi.
- Akses database antarproject dibatasi.
- Credential tidak bocor ke UI/log.

## 10. Fase 6 — Reliability dan multi-user

Implementasikan sesuai kebutuhan:
- Organization/team management.
- Roles dan project permissions.
- Tenant isolation pada seluruh query dan API.
- Persistent jobs dan recovery setelah restart.
- Retry policy dengan backoff dan batas percobaan.
- Idempotency untuk operasi deployment.
- Timeout dan cancellation.
- Resource admission/concurrency limits.
- Monitoring dan health endpoints.
- Backup scheduler dan restore verification.
- Retention policy untuk releases, logs, dan build cache.
- Persiapan multi-server tanpa memaksakan kompleksitas pada single-server mode.

Acceptance criteria:
- Restart API/worker tidak menghilangkan job yang tersimpan.
- Job tidak dieksekusi berulang tanpa kontrol.
- Tenant tidak dapat mengakses resource tenant lain.
- Build concurrency dan resource dapat dibatasi.
- Backup dapat dipulihkan dan hasilnya diverifikasi.

## 11. Fase 7 — UI/UX

Buat UI profesional, ringan, konsisten, dan responsive.

Prioritas halaman:
- Overview.
- Websites/Apps.
- New Project / Import Git Repository.
- Repository picker.
- Project settings.
- Deployment history/timeline.
- Build logs.
- Domains/SSL.
- Runtime/process.
- Database manager.
- Backups.
- Server monitoring.
- Settings/team.

Jaga aksesibilitas, loading/error/empty states, validasi form, dan feedback operasi. Hindari animasi berat dan polling agresif. Jangan membuat UI palsu untuk fitur backend yang belum tersedia.

## 12. Fase 8 — Testing, hardening, dan release candidate

Tambahkan dan jalankan pengujian yang sesuai:
- Go unit tests dan integration tests.
- Frontend lint/build/tests.
- Database migration tests.
- SQLite tests.
- PostgreSQL adapter tests hanya jika adapter internal memang dibuat.
- Authentication/authorization tests.
- Tenant isolation tests.
- GitHub OAuth/App/webhook tests.
- Webhook replay/duplicate tests.
- Deployment pipeline tests.
- Failed build/start/health check tests.
- Rollback tests.
- Installer/release artifact tests.
- Docker build tests jika Docker didukung.
- Security regression tests.

Buat/perbarui:
- `TEST_REPORT.md`
- `INSTALLATION.md`
- `RELEASE_CHECKLIST.md`
- `SECURITY_REVIEW.md`
- `IMPLEMENTATION_STATUS.md`

Jangan menyatakan production-ready hanya karena frontend/backend berhasil dibuild. Catat test yang belum ada, belum dapat dijalankan, atau gagal.

## 13. Resource policy

Targetkan instalasi yang hemat resource:
- Hindari microservices yang tidak diperlukan.
- Batasi concurrent builds secara default.
- Pisahkan proses API dan worker secara logis.
- Jangan menjalankan service yang tidak diperlukan.
- Batasi CPU/RAM/disk untuk build.
- Bersihkan cache dan release lama berdasarkan retention policy.
- Paginate/stream logs; jangan memuat seluruh log ke memory.
- Hindari goroutine, polling, dan background jobs tanpa batas.
- Pastikan build tidak menghabiskan resource aplikasi yang sedang melayani traffic.
- Ukur penggunaan resource aktual; jangan membuat klaim angka tanpa benchmark.

## 14. Production safety — larangan

Selama pengembangan dan pengujian:
- Jangan deploy ke VPS production.
- Jangan mengakses atau mengubah server production.
- Jangan mengubah DNS/domain eksternal.
- Jangan menghapus database, file, atau source pengguna.
- Jangan mengubah layanan ARVEPoS, 9Router, atau layanan produksi lain.
- Jangan menjalankan operasi destruktif tanpa persetujuan eksplisit.
- Jangan mengubah konfigurasi global host tanpa backup dan konfirmasi.
- Jangan commit atau mengunggah secret.

Gunakan local/staging terisolasi. Jika sebuah test memerlukan privilege sistem atau berpotensi mengubah host, jelaskan risikonya dan minta persetujuan sebelum menjalankannya.

## 15. Progress tracking wajib

Buat/perbarui `IMPLEMENTATION_STATUS.md` dengan format:

```markdown
# ARVEDEPLOY Implementation Status

## Current Phase
## Completed
## In Progress
## Blocked
## Tests
## Changed Files
## Remaining Risks
## Next Action
```

Setelah setiap fase:
1. Jalankan tests yang relevan.
2. Tinjau diff dan pastikan tidak ada perubahan tidak sengaja.
3. Perbarui dokumentasi.
4. Perbarui `IMPLEMENTATION_STATUS.md`.
5. Commit fase jika seluruh acceptance criteria terpenuhi dan repository mengizinkan commit.
6. Lanjutkan ke fase berikutnya.

Jangan membuat commit jika identitas Git belum dikonfigurasi atau commit tidak diizinkan; laporkan dengan jelas.

## 16. Definition of Done

Release candidate baru dapat dipertimbangkan jika:
- Instalasi dan upgrade berjalan.
- Internal SQLite berfungsi tanpa PostgreSQL wajib.
- Server panel inti bekerja.
- GitHub repository picker berfungsi untuk akses yang diizinkan.
- Automatic deployment dan build logs berfungsi.
- Release management dan health check berfungsi.
- Rollback benar-benar diuji.
- Zero-downtime flow diuji pada runtime yang mendukungnya.
- Security dan tenant isolation diuji.
- Installer sesuai dengan artifact release.
- Dokumentasi cocok dengan implementasi aktual.
- Tidak ada blocker P0 yang diketahui.

## 17. Master execution instruction

Mulai dari **Fase 0** dan kerjakan berurutan. Implementasikan perubahan nyata, bukan hanya membuat rencana. Jangan melewati acceptance criteria. Setelah setiap fase, test, tinjau diff, perbarui dokumentasi dan `IMPLEMENTATION_STATUS.md`, lalu lanjutkan ke fase berikutnya.

Prioritas utama:

**SECURITY → DEPLOYMENT ENGINE → GITHUB AUTO DEPLOY → SERVER PANEL → RUNTIME/DATABASE MANAGER → RELIABILITY → UI/UX → RELEASE HARDENING**

Jika kapasitas sesi hampir habis atau ada blocker:
- Berhenti dengan aman.
- Jangan meninggalkan proses destruktif berjalan.
- Simpan perubahan.
- Perbarui `IMPLEMENTATION_STATUS.md`.
- Tulis langkah tepat untuk melanjutkan.

Mulai sekarang dengan memeriksa repository dan membuat branch kerja. Jangan deploy ke production.
