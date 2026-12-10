# Security Policy & Threat Model

## 1. Prinsip
Least privilege, secure defaults, defense in depth, secret minimization, immutable releases, auditable operations.

## 2. Aset yang dilindungi
- Credential GitHub (token koneksi dan deployment token).
- Secret aplikasi dan environment variables.
- Database metadata dan data project.
- Host OS, Docker daemon, Nginx, private key TLS.
- Workspace dan terminal session pengguna.

## 3. Ancaman utama
- Developer mencoba keluar dari project scope.
- Artifact atau output build berisi path traversal, malware, symlink, atau
  binary berbahaya.
- Kode repository mencoba keluar dari sandbox build atau membaca secret
  control plane.
- Webhook palsu/replay.
- Secret bocor melalui log, command line, environment, atau terminal.
- Container escape / kernel exploit.
- SSRF dari webhook/artifact fetcher.
- Nginx config injection melalui hostname/path.
- Disk/RAM exhaustion melalui deployment, build, atau terminal.

## 4. Kontrol control plane
- Password hashing dengan algoritma modern yang terkonfigurasi kuat.
- MFA untuk owner/admin sebagai target rilis.
- RBAC server-side dan project-scoped authorization.
- Session cookie HttpOnly, Secure pada HTTPS, SameSite sesuai alur.
- CSRF protection untuk aksi berbasis cookie.
- Rate limit login, terminal session, webhook, dan artifact intake.
- Audit log untuk aksi sensitif; jangan catat secret.

## 5. Secret management
- Enkripsi secret saat tersimpan dengan key encryption terpisah.
- Master key disimpan di `/etc/arvedeploy/arvedeploy.env` dengan mode `0640`, owner `root:arvedeploy`; hanya service control plane yang dapat membacanya.
- Token GitHub dengan scope minimum dan masa berlaku singkat.
- Token koneksi GitHub disimpan hanya sebagai ciphertext AES-256-GCM di
  `github_connections`; API hanya mengembalikan account dan timestamp.
- Token didekripsi sesaat sebelum checkout dan diteruskan ke git lewat
  environment config, bukan argumen proses atau URL. File token mode `0600`
  berada di bawah `/var/lib/arvedeploy/builds`, dihapus setelah checkout, dan
  tidak pernah ditulis ke log atau audit metadata.
- Redaksi log dan error response.
- Rotasi credential dan prosedur revoke.
- Jangan commit `.env`, token, private key, dump DB, atau file konfigurasi produksi.

## 6. Artifact security
- Verifikasi checksum dan asal pipeline.
- Batas ukuran, file count, decompression ratio, dan waktu ekstraksi.
- Tolak path traversal, symlink escape, hardlink, device node, dan file tidak diizinkan.
- Ekstrak non-root di staging.
- Jangan menjalankan hook/script artifact sebagai root.
- Artifact tidak boleh mengubah konfigurasi Nginx atau systemd secara langsung.
- Output source build menjalani validasi yang sama sebelum dipaketkan; symlink,
  special file, dan output di luar workspace ditolak. Batas ukuran dan jumlah
  file berlaku pada staging dan archive.

## 7. Terminal sandbox (fase lanjutan)
- Terminal hanya per project yang diberikan.
- Container dibuat on-demand, bukan satu container idle per project.
- Non-root UID, read-only root filesystem bila memungkinkan, `no-new-privileges`, drop capabilities, PID/memory/CPU limits.
- Tidak privileged, tidak host PID/network namespace, tidak Docker socket.
- Mount hanya workspace project yang diperlukan; read-only untuk input dan tidak pernah mount release aktif writable.
- Network egress deny-by-default atau allowlist.
- Short-lived ticket terikat user/project/session; validasi WebSocket Origin.
- Idle timeout 10 menit, max session 30 menit sebagai default awal.
- Baseline 2 GB: satu sesi aktif global dan admission control.
- Jangan log raw keystrokes secara default; simpan metadata sesi dan event administratif.

Docker adalah lapisan isolasi praktis, bukan batas keamanan sempurna terhadap kode bermusuhan. Untuk multi-tenant hostile workloads, evaluasi gVisor, microVM, atau host terpisah.

## 7.1 Isolasi runtime native
- Artifact tidak pernah dieksekusi oleh worker sebagai `arvedeploy` atau root.
- Setiap release berjalan sebagai transient systemd unit dengan
  `DynamicUser=yes`, sehingga setiap aplikasi mendapat UID transient sendiri.
- Identitas bersama hanya **group per project** `arvedeploy-app-<key>`; tidak ada
  lagi user/group bersama `arvedeploy-apps` untuk runtime. Aplikasi A tidak
  dapat membaca release aplikasi B.
- Release code bersifat **read-only** (`ReadOnlyPaths`). Writable state dan cache
  berada di `/var/lib/arvedeploy/apps/<key>` dan
  `/var/cache/arvedeploy/apps/<key>` (owner `root:<group project>`, mode
  `0770`) lewat `ReadWritePaths`, terpisah dari release.
- Sandbox: `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`,
  `ProtectKernelTunables`, `ProtectKernelModules`, `ProtectControlGroups`,
  `RestrictSUIDSGID`, `CapabilityBoundingSet=`, `RestrictNamespaces`,
  `PrivateDevices`, `PrivateIPC`, `RemoveIPC`, `LockPersonality`,
  `RestrictRealtime`, `RestrictAddressFamilies`.
- Resource limit: `MemoryMax=256M`, `CPUQuota=80%`, `TasksMax=64`,
  `Restart=on-failure`.
- Environment aplikasi ditulis mode `0600` di luar release directory; user
  aplikasi tidak dapat membacanya. Variabel `ARVEDEPLOY_*` ditolak. `HOME`
  dihapus dari `EnvironmentFile` agar tidak menimpa state dir helper.
- Aset static (`react-static`) sengaja world-readable karena disajikan Nginx;
  release native tetap privat per project.
- Aplikasi tidak mendapat akses ke Docker socket, DSN database, master key,
  webhook secret, atau file control plane.

## 7.2 Privilege escalation
- Sudoers hanya mengizinkan `nginx -t`, `systemctl reload nginx`, wrapper
  Certbot, helper runtime, dan helper build dengan argumen yang divalidasi.
- `arvedeploy-certbot` hanya menerima `certonly --webroot` untuk domain/email
  valid; `--config`, hook, plugin, path alternatif, CSR, dan wildcard ditolak.
- `arvedeploy-runtime` hanya menerima unit `arvedeploy-app-*`, release di bawah
  `/var/lib/arvedeploy/releases`, entrypoint relatif yang executable, port
  1024–65535, env file mode `0600/0640`, dan log di bawah releases root. Helper
  menurunkan project dari path release, membuat group `arvedeploy-app-<key>`,
  dan menetapkan permission release/state/cache sendiri.
- `arvedeploy-build` hanya menerima `resolve`, `checkout`, `run`, dan
  `cleanup`; URL wajib `https://github.com/<owner>/<repo>.git`, SHA 40 hex,
  workspace di bawah `/var/lib/arvedeploy/builds`, output dir/build target
  relatif dan aman, serta preset `react-static`/`go-binary` dengan perintah
  tetap. Tidak ada shell bebas.
- Build berjalan sebagai `arvedeploy-apps` dalam transient systemd unit dengan
  `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`,
  `ReadWritePaths` hanya workspace, dan cgroup limit. Isolasi build masih parsial
  (user build bersama); worker memproses job serial dan workspace `0750`.
- Worker hanya menulis site Nginx di `/etc/nginx/arvedeploy.d`; tidak ada akses
  tulis ke seluruh `/etc/nginx`, `/etc/letsencrypt`, `/var/lib/letsencrypt`,
  `/var/www/certbot`, atau `/var/log/letsencrypt`. Certbot berjalan sebagai root
  lewat wrapper terbatas.
- Tidak ada akses sudo generik (`ALL=(ALL) NOPASSWD: ALL`).

## 8. Host hardening
- Service account non-root.
- systemd sandboxing (NoNewPrivileges, ProtectSystem, ProtectHome, PrivateTmp, capability bounding) setelah kompatibilitas diuji.
- PostgreSQL bind lokal/private.
- Firewall hanya membuka ingress perlu.
- SSH hardening tidak boleh mengunci operator keluar.
- Patch OS dan dependency terjadwal.
- Backup terenkripsi dan offsite.

## 9. Network & SSRF
- Jangan fetch URL arbitrary dari project tanpa validasi.
- Block loopback, link-local, private metadata endpoints, dan internal control-plane ranges untuk fetcher.
- Revalidate DNS dan redirect target.
- Webhook signature diverifikasi atas raw body.

## 10. Incident response
1. Isolasi project/session atau credential yang terdampak.
2. Revoke token dan rotasi secret.
3. Simpan audit/log yang relevan tanpa mengubah bukti.
4. Periksa host, container, artifact, dan akses jaringan.
5. Restore dari backup bersih jika integritas host diragukan.
6. Dokumentasikan dampak, root cause, dan mitigasi.

## 11. Security reporting
Laporkan kerentanan secara privat kepada maintainer sebelum publikasi detail. Jangan sertakan secret pengguna dalam laporan. Tetapkan alamat security contact sebelum repository dibuka untuk publik.

## 12. Runtime mode dan isolasi build (2026-12-06)

- Production **wajib** `ARVEDEPLOY_RUNTIME_MODE=systemd`. Mode `process`
  menjalankan kode tenant sebagai user control plane sehingga dapat membaca
  master key, DSN, webhook secret, dan token GitHub. Mode `process` hanya
  diizinkan bila operator menyetel `ARVEDEPLOY_ALLOW_PROCESS_RUNTIME=1`
  (dipakai deployment container yang memang menjalankan proses di dalam
  container).
- Build workspace tidak pernah world-readable/writable. Setelah build, helper
  menyerahkan workspace ke worker (`SUDO_UID`) dengan mode `0750`/`0640`.
- Token file wajib bukan symlink, bukan hardlink, mode `0600/0640`, dan
  dimiliki root/worker/invoker.
- Nilai environment aplikasi menolak `'`, `"`, dan `\` agar tidak dapat
  menggabungkan baris pada `EnvironmentFile=` systemd.
- Unit aplikasi dan build memakai `CapabilityBoundingSet=`,
  `RestrictNamespaces`, `PrivateDevices`, `PrivateIPC`, `RemoveIPC`,
  `LockPersonality`, `RestrictRealtime`, dan `RestrictAddressFamilies`.
- Rollback dan log stream mengembalikan 404 seragam untuk deployment di luar
  tenant; audit endpoint hanya untuk owner.
