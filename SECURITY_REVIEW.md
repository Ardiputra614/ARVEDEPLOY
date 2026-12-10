# ARVEDEPLOY Security Review

Tanggal: 2026-12-06

Branch: `main` (hardening belum di-commit)
Lingkup: backend Go, dashboard, migration, installer, uninstaller, systemd, sudoers, helper runtime/build/certbot, Nginx. Tidak ada deployment atau perubahan host produksi.

Status keseluruhan: **staging-ready dengan syarat host E2E; belum production-ready**.

## 1. Acceptance criteria

| Kriteria | Status | Bukti / catatan |
|---|---|---|
| Tidak ada default admin credential | ✅ | Bootstrap via env; production fail-closed tanpa bootstrap/user. |
| Tenant tidak bisa baca/ubah resource tenant lain | ✅ (unit + integration) | Endpoint di-scope; integration test PostgreSQL menguji domain/release/deployment/env lintas project. |
| Secret tidak muncul di response/log/error | ⚠️ Sebagian | Env var hanya masked; audit tidak mencatat value; token GitHub terenkripsi dan tidak dikembalikan. Review log menyeluruh belum selesai. |
| Production menolak config keamanan wajib yang hilang | ✅ | Master key, DSN, webhook secret, runtime mode aman. |
| Aplikasi terisolasi per identitas | ✅ (implemented + unit-tested) | `DynamicUser` + group per project; release `ReadOnlyPaths`; host E2E belum. |
| Aplikasi tidak bisa baca secret control plane | ✅ (implemented) | Env file `0600` di luar release; `ARVEDEPLOY_*` ditolak; host E2E belum. |
| Aplikasi tidak bisa baca data aplikasi lain | ✅ (implemented) | Group per project + release `0750`/`0640`; static assets publik. |
| Release aktif read-only | ✅ (implemented + unit-tested) | `ReadOnlyPaths`, tidak ada `ReadWritePaths=<release>`; state/cache terpisah. |
| Nginx/Certbot tidak dikendalikan bebas oleh worker | ✅ (implemented) | Worker hanya menulis `/etc/nginx/arvedeploy.d`; sudo allowlist; certbot wrapper. |
| PostgreSQL integration test | ✅ | 7 test lulus terhadap PostgreSQL 14 sementara. |
| Migrasi dari kosong dan upgrade | ✅ | 001→004, termasuk backfill `repo_full_name` dan versi 4. |
| Deployment/rollback E2E | ❌ | Belum diuji di host staging. |
| Resource limit build/runtime | ✅ (implemented) | cgroup + timeout; benchmark belum. |
| Installer dry-run tidak mengubah sistem | ✅ | Dijalankan lokal; exit sebelum perubahan. |
| Uninstaller tidak menghapus data pengguna | ✅ (implemented) | Default preserve DB/release/config; purge butuh konfirmasi. |
| Dokumentasi sesuai kondisi aktual | ✅ | Dokumen utama disinkronkan. |

## 2. Kontrol yang sudah diimplementasikan

### 2.1 Runtime aplikasi
- Setiap aplikasi native berjalan sebagai transient systemd unit dengan `DynamicUser=yes`.
- Group per project `arvedeploy-app-<key>`; tidak ada lagi group bersama `arvedeploy-apps` untuk runtime.
- Sandbox: `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`,
  `ProtectKernelTunables`, `ProtectKernelModules`, `ProtectControlGroups`,
  `RestrictSUIDSGID`, `CapabilityBoundingSet=`, `RestrictNamespaces`,
  `PrivateDevices`, `PrivateIPC`, `RemoveIPC`, `LockPersonality`,
  `RestrictRealtime`, `RestrictAddressFamilies`.
- Resource: `MemoryMax=256M`, `CPUQuota=80%`, `TasksMax=64`, `Restart=on-failure`.
- Release code `ReadOnlyPaths`; writable state/cache per project di
  `/var/lib/arvedeploy/apps/<key>` dan `/var/cache/arvedeploy/apps/<key>`
  (owner `root:<group project>`, mode `0770`).
- Environment file `0600` di luar release; `HOME` dihapus dari file agar tidak
  menimpa state dir helper.

### 2.2 Nginx dan Certbot
- Worker hanya menulis direktori milik ARVEDEPLOY `/etc/nginx/arvedeploy.d`.
- Include snippet `/etc/nginx/conf.d/arvedeploy-sites.conf` memuat hanya
  `arvedeploy.d/*.conf`.
- Site hasil worker diawali marker `# Managed by ARVEDEPLOY`.
- Worker tidak lagi menulis `/etc/letsencrypt`, `/var/lib/letsencrypt`,
  `/var/www/certbot`, atau `/var/log/letsencrypt`.
- Certbot hanya lewat wrapper `certonly --webroot` untuk domain/email valid;
  opsi config/hook/plugin/wildcard ditolak. Certbot berjalan sebagai root.
- `nginx -t` dijalankan sebelum reload; rollback config jika apply gagal.

### 2.3 Build
- Helper build hanya menerima `resolve`, `checkout`, `run`, `cleanup`.
- URL wajib `https://github.com/<owner>/<repo>.git`, SHA 40 hex, workspace di
  bawah `/var/lib/arvedeploy/builds`, preset `react-static`/`go-binary`.
- Sandbox build: `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`,
  `PrivateTmp`, `ReadWritePaths` hanya workspace, `MemoryMax=1G`,
  `MemorySwapMax=0`, `CPUQuota=200%`, `TasksMax=256`, `RuntimeMaxSec=1200`.
- Setelah build, workspace di-chown ke worker dan `0750`/`0640`.

### 2.4 Artifact intake
- Endpoint upload memerlukan autentikasi dan izin `deploy:trigger` pada project.
- Seluruh body multipart dibatasi `MaxBytesReader`; field manifest dibatasi 64 KiB.
- `maxMultipartMemory` 8 MiB membuat upload besar tumpah ke temp file, dan
  `MultipartForm.RemoveAll()` membersihkan temp file setelah request.
- Manifest wajib schema 1, project ID valid, commit SHA 40 hex, SHA-256 64 hex,
  entrypoint relatif, dan preset yang benar-benar didukung.
- Hanya `react-static` dan `go-binary` diterima; preset lain ditolak di API dan
  validator manifest, bukan baru saat deploy.
- Digest diverifikasi sebelum ekstraksi; path traversal, symlink/hardlink keluar,
  device node, dan archive bomb ditolak.

### 2.5 Database
- Migration 001–004 dapat dijalankan dari database kosong dan upgrade.
- FK nullable (`release_id`, `project_id` notifikasi/monitoring) disimpan
  `NULL`, bukan string kosong.
- Recovery job lease selalu di-commit, termasuk saat tidak ada job kandidat.
- Tenant scoping diuji untuk domain, release, deployment, env var, membership.

### 2.6 GitHub dan secret
- Token GitHub disimpan sebagai ciphertext AES-256-GCM di
  `github_connections`; API hanya mengembalikan account/timestamp.
- Token didekripsi sesaat sebelum checkout/resolve, diteruskan lewat environment
  config git (bukan argumen/URL), file token `0600` dihapus setelah checkout.
- Webhook signature diverifikasi atas raw body; delivery ID idempotent.
- `ARVEDEPLOY_*` ditolak di environment aplikasi.

### 2.7 Installer/uninstaller
- Dry-run keluar sebelum perubahan host.
- Idempotent; backup config ARVEDEPLOY sebelum menimpa.
- Tidak menghapus default site atau vhost lain.
- Sudoers divalidasi `visudo -cf`.
- Uninstaller default mempertahankan `/etc/arvedeploy`, `/var/lib/arvedeploy`,
  `/var/cache/arvedeploy`, dan database; `--purge-data` butuh konfirmasi.

## 3. Risiko tersisa

| Risiko | Tingkat | Catatan |
|---|---|---|
| Host E2E belum dijalankan | **Tinggi** | systemd/cgroup/nginx/certbot/sudo/reboot belum dibuktikan di host nyata. |
| Build isolation parsial | Sedang | Build memakai user bersama `arvedeploy-apps`; worker serial + workspace `0750`. |
| Queue tidak dibatasi | Sedang | Job `pending` tidak memiliki batas eksplisit. |
| `BuildConcurrency`/`ApplyConcurrency` bukan gate | Rendah | Nilai hanya dilaporkan; worker serial. |
| Expiry sertifikat sulit dibaca worker | Rendah | `/etc/letsencrypt` biasanya `0700 root`; perlu helper/ACL. |
| Zero-downtime belum terbukti | Sedang | Release lama dihentikan setelah release baru sehat, belum diuji dengan traffic. |
| Static release world-readable | Rendah | Aset publik; native release privat per project. |
| Review log/error menyeluruh | Sedang | Belum ada audit menyeluruh semua jalur error. |

## 4. Rekomendasi

1. Jalankan host E2E di VM staging bersih (lihat `TEST_REPORT.md`).
2. Verifikasi permission dan cgroup sebagai user non-root.
3. Uji certbot issuance/renewal dan reboot.
4. Benchmark 1 vCPU/2 GB dan uji traffic sebelum klaim zero-downtime.
5. Pertimbangkan isolasi build per project dan queue bound untuk multi-tenant hostile.
6. Jangan menyatakan production-ready sebelum semua di atas lulus.
