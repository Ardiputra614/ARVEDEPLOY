# Application Deployment Workflow

## 1. Model build
ARVEDEPLOY mendukung dua alur:

1. **Build dari source GitHub** (default bila project punya `repo_full_name`).
   Worker me-resolve commit, menjalankan checkout dan build di sandbox systemd,
   lalu memvalidasi serta mematerialisasi output sebagai artifact immutable.
2. **Upload artifact** dari CI eksternal. VPS hanya menerima tar.gz yang sudah
   tervalidasi; source tidak dieksekusi untuk alur ini.

Keduanya berakhir pada kontrak artifact yang sama: manifest, SHA-256, validasi
path, materialisasi release immutable, health check, lalu traffic switch.

## 2. Alur source deploy
1. Webhook `push` terverifikasi untuk repository dan branch project, atau
   operator memicu deploy manual.
2. Jika `commit_sha` kosong, worker me-resolve head branch dengan
   `git ls-remote`.
3. `arvedeploy-build checkout` mengambil **commit SHA penuh** (shallow fetch),
   memverifikasi `HEAD` sama dengan SHA yang diminta.
4. Build dijalankan dengan perintah tetap sesuai preset, sebagai user
   `arvedeploy-apps` di transient systemd unit.
5. Output divalidasi (tidak ada symlink/device node, batas ukuran dan jumlah
   file), dipaketkan menjadi `artifact.tar.gz` + `manifest.json`, lalu
   ditempatkan di staging `<releases>/<project>/staging/<sha>`.
6. Worker mematerialisasi staging ke release immutable, menjalankan health
   check, dan mengalihkan traffic. Jika gagal, release aktif sebelumnya tetap
   melayani traffic.

Webhook selalu membangun ulang dari source. Artifact staging lama tidak dipakai
ulang untuk deployment webhook. Deploy manual boleh memakai artifact upload.

## 3. Preset build
### React static (`react-static`)
- `npm ci` bila `package-lock.json` ada, selain itu `npm install`.
- `npm run build`.
- Output diambil dari `output_dir` (default `dist`) dan wajib punya
  `index.html`.
- Nginx menyajikan release aktif.

### Go binary (`go-binary`)
- `go build -trimpath -buildvcs=false` pada `build_target` (default `.`).
- Binary hasil build dijalankan sebagai entrypoint `app`.
- Berjalan sebagai transient systemd unit dengan `DynamicUser=yes` dan group per
  project `arvedeploy-app-<key>`, sandbox dan cgroup limit; tidak boleh
  membutuhkan root. Release bersifat read-only; state/cache per project berada
  di luar release.

### Next.js, Docker, dan Go + React embedded
Belum didukung. Backend menolak preset ini sampai runtime, isolasi, dan
pengujiannya tersedia.

## 4. Sandbox build
`arvedeploy-build` dipanggil worker lewat sudo dengan allowlist argumen.
Helper memvalidasi URL `https://github.com/<owner>/<repo>.git`, branch, SHA,
workspace di bawah `/var/lib/arvedeploy/builds`, output dir, dan build target.

Build berjalan sebagai `arvedeploy-apps` dengan:

- `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`,
  `PrivateTmp=yes`;
- `ProtectKernelTunables`, `ProtectKernelModules`, `ProtectControlGroups`,
  `RestrictSUIDSGID`;
- `ReadWritePaths` hanya workspace build;
- `MemoryMax=1G`, `MemorySwapMax=0`, `CPUQuota=200%`, `TasksMax=256`,
  `RuntimeMaxSec=1200`.

Toolchain tersedia di `/opt/arvedeploy-toolchain` atau versi sistem yang
memenuhi syarat. Workspace build dihapus setelah selesai.

## 5. Kredensial GitHub
Owner menghubungkan satu token GitHub melalui **Settings → GitHub**. Token
diverifikasi ke API GitHub, dienkripsi AES-256-GCM dengan master key, dan
disimpan di `github_connections`. Token hanya didekripsi saat checkout/resolve;
tidak pernah dikembalikan API atau ditulis ke log.

Untuk repository privat, token butuh akses baca repository. Untuk listing
repository/branch di dashboard, token butuh scope `repo`. Gunakan token
fine-grained dengan masa berlaku terbatas bila memungkinkan; GitHub App
installation token juga dapat dipakai. Kredensial GitHub App (private key,
webhook App) tetap dikonfigurasi manual dan tidak dibuat otomatis oleh
installer.

## 6. Artifact intake manual
- Autentikasi request dan ikat artifact ke project/commit.
- Terapkan batas ukuran, timeout, rate limit, dan kuota disk.
- Verifikasi digest sebelum ekstraksi.
- Tolak path traversal, absolute path, symlink keluar, hardlink, dan device
  node.
- Ekstrak sebagai user non-root ke staging.

## 7. Activation strategy
React static: buat release directory, validasi, update symlink atomik, reload
Nginx, smoke test, rollback symlink jika gagal.

Dynamic runtime: buat candidate slot, jalankan di port internal baru, health
check, update upstream, reload Nginx, verifikasi. Jika resource tidak cukup
untuk dua slot, tolak atau gunakan restart terkontrol dengan downtime yang
diinformasikan.

## 8. Health checks
Setiap project mendefinisikan path, expected status, timeout, interval, dan
jumlah percobaan. Check dilakukan dari VPS ke candidate sebelum traffic switch.
Setelah switch, lakukan smoke test melalui Nginx.

## 9. Rollback
- Pilih release sukses sebelumnya.
- Pastikan artifact, env schema, dan runtime masih tersedia.
- Aktifkan kembali release dan health check.
- Catat alasan/aktor rollback.
- Jangan otomatis membalikkan migrasi database. Gunakan migration
  expand/contract, backup, dan prosedur restore terpisah.

## 10. Retention dan disk
- Simpan 2–3 release terakhir per project sebagai default awal.
- Jangan menghapus release aktif atau release yang sedang digunakan rollback.
- Rotate log dan batasi artifact cache.
- Berhenti menerima deployment baru jika free disk di bawah ambang aman.
- Backup penting disimpan di luar VPS.

## 11. Webhook
- Verifikasi signature GitHub atas raw body.
- Cocokkan repository dan branch persis.
- Proses delivery ID secara idempotent.
- Webhook hanya memicu pipeline; jangan menjalankan perintah shell dari payload.

## 12. Batasan yang belum diuji di host
Logika store, migrasi 001–004, tenant scoping, job lease/recovery, dan atomic
active release sudah diuji terhadap PostgreSQL 14 sementara (lihat
`TEST_REPORT.md`). Yang **belum** diuji end-to-end di host nyata: checkout/build
GitHub asli, aktivasi unit systemd `DynamicUser`/group per project, batas cgroup,
boundary sudo, `nginx -t` + reload dengan include dir baru, certbot
issuance/renewal, reboot, serta deployment/rollback penuh. Uji di host staging
sebelum produksi; jangan mengklaim zero-downtime tanpa traffic test.
