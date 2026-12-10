# Installation & Installer Design

## 1. Status
Dokumen ini menetapkan perilaku `install.sh`; installer produksi baru boleh dipublikasikan setelah implementasi dan uji idempotency/security selesai. Installer memerlukan binary/API dan dashboard release yang telah dibangun. Dokumen ini tidak menyatakan bahwa artifact tersebut sudah tersedia.

## 2. Target
- Ubuntu Server LTS 64-bit yang masuk daftar dukungan release.
- Baseline: 1 vCPU, RAM 2 GB, SSD 40 GB.
- Akses root/sudo dan koneksi internet.
- DNS domain diarahkan ke IP VPS untuk SSL otomatis.

## 3. Mode akses dashboard
Default `both`:
- Akses IP: `http://IP-VPS` untuk bootstrap/akses darurat sesuai kebijakan.
- Akses domain: `https://deploy.example.com` setelah DNS valid dan sertifikat terbit.
- Domain menjadi origin canonical untuk cookie secure, OAuth callback, dan webhook URL.
- Jangan mengizinkan sesi login yang sama berpindah origin secara tidak aman.

## 4. SSL otomatis
- Pasang Certbot/plugin Nginx atau ACME client yang dipilih dan dipin.
- Minta hostname dashboard hanya setelah validasi DNS A/AAAA dan port 80.
- Buat konfigurasi Nginx HTTP challenge, terbitkan sertifikat, lalu aktifkan HTTPS.
- Redirect domain HTTP ke HTTPS setelah sertifikat valid.
- Uji renewal timer dan konfigurasi `nginx -t`.
- Jika domain belum tersedia, selesaikan instalasi dalam mode IP/HTTP dan tampilkan instruksi mengaktifkan domain/SSL nanti.
- Jangan mencoba menerbitkan sertifikat Let's Encrypt untuk alamat IP biasa.

## 5. Tahapan installer
1. Parse opsi dan tampilkan ringkasan perubahan.
2. Cek root, OS, arsitektur, CPU, RAM, disk, DNS, port, dan koneksi.
3. Cek apakah instalasi lama ada; backup konfigurasi sebelum upgrade.
4. Buat user/group sistem `arvedeploy` tanpa shell login.
5. Buat direktori dengan ownership dan permission minimum.
6. Instal Nginx, PostgreSQL, dan utilitas yang dibutuhkan. Docker Engine hanya dipasang jika preset yang membutuhkannya dipilih.
7. Konfigurasi PostgreSQL lokal, role database, dan password acak.
8. Pasang binary/dashboard release yang checksum/signature-nya diverifikasi.
9. Buat environment file mode 0600 dan secret acak.
10. Jalankan migration dengan backup metadata terlebih dahulu.
11. Buat systemd unit API/worker, helper runtime (`arvedeploy-runtime`), helper build (`arvedeploy-build`), helper Certbot, sudoers allowlist, direktori build, dan Nginx site khusus ARVEDEPLOY.
12. Aktifkan firewall hanya untuk port yang diperlukan; jangan mengubah SSH tanpa persetujuan.
13. Konfigurasikan domain/SSL bila DNS valid.
14. Start service dan jalankan health check.
15. Cetak URL, status TLS, lokasi log, dan langkah berikutnya tanpa mencetak secret.

## 6. Instalasi satu command

Installer dapat dijalankan langsung dari GitHub tanpa clone:

```bash
curl -fsSL https://raw.githubusercontent.com/Ardiputra614/ARVEDEPLOY/main/scripts/install.sh \
  | sudo bash -s -- \
      --domain deploy.example.com \
      --admin-email admin@example.com \
      --acme-email admin@example.com
```

Saat dijalankan lewat pipe, installer mendeteksi bahwa source belum ada, meng-clone
branch `main` secara shallow ke direktori sementara, lalu menjalankan ulang dirinya
dari salinan tersebut. Prompt tetap membaca `/dev/tty`, sehingga `curl | sudo bash`
tidak menggantung menunggu stdin.

Preflight tanpa perubahan (tidak perlu root):

```bash
curl -fsSL https://raw.githubusercontent.com/Ardiputra614/ARVEDEPLOY/main/scripts/install.sh \
  | bash -s -- --dry-run --domain deploy.example.com
```

`--dry-run` menampilkan OS, disk, status Nginx/PostgreSQL, port yang terpakai,
keberadaan instalasi lama, dan file konfigurasi yang akan ditulis, lalu keluar
tanpa menyentuh host.

Installer memastikan toolchain source build selalu tersedia. Jika `Go 1.22+`
atau `Node.js 18+` tidak memenuhi syarat, installer mengunduh toolchain resmi
yang dipin (`Go 1.22.12`, `Node.js 20.18.1`) ke `/opt/arvedeploy-toolchain`,
memverifikasi SHA-256, dan memakainya untuk build backend, dashboard, dan
deployment dari source. Toolchain sistem yang dipakai aplikasi lain tidak
diubah.

Jika VPS offline atau hanya memakai artifact upload (build di CI eksternal),
gunakan `--skip-toolchain`. Installer tidak mengunduh Go/Node; source build
akan gagal sampai toolchain dipasang manual, tetapi deployment artifact tetap
berjalan. Backend/dashboard tetap dibangun bila binary/dist belum ada dan
toolchain sistem tersedia.

Versi pin berada di `scripts/install.sh` (`GO_VERSION_PIN`,
`NODE_VERSION_PIN`). Repo yang membutuhkan versi lebih baru harus menaikkan
pin atau memasang toolchain yang cocok; build memakai `GOTOOLCHAIN=local`
sehingga tidak mengunduh toolchain otomatis saat build.

Source alternatif dapat diatur lewat environment:

```bash
ARVEDEPLOY_REPO_URL=https://github.com/org/fork.git ARVEDEPLOY_INSTALL_REF=release \
  sudo -E bash scripts/install.sh --domain deploy.example.com --admin-email admin@example.com
```

## 7. Opsi CLI
```text
--domain deploy.example.com
--access both|domain|ip
--ssl auto|manual|off
--release-version VERSION
--admin-email EMAIL
--admin-password PASS
--acme-email EMAIL
--non-interactive
--skip-docker
--yes
--dry-run
--skip-toolchain
```
Nilai default: `--access both`, `--ssl auto`. Opsi `--yes` tidak boleh melewati pemeriksaan keselamatan atau menghapus data. Installer menolak port 8080 yang sudah dipakai service lain dan domain yang sudah diklaim vhost Nginx lain (selain `arvedeploy.conf`).

## 8. Idempotency dan failure handling
- Aman dijalankan ulang; jangan membuat database/user duplikat.
- Gunakan file lock installer.
- Simpan log installer dengan permission terbatas dan redaksi secret.
- Backup config sebelum modifikasi.
- Jika langkah gagal, hentikan proses dan tampilkan langkah pemulihan.
- Jangan menghapus database, release, atau konfigurasi lama saat rollback installer.
- Jangan menonaktifkan firewall/SSH security secara otomatis.

## 9. Upgrade
- Download release baru ke staging.
- Verifikasi checksum/signature.
- Backup DB/config.
- Jalankan migration yang kompatibel.
- Ganti binary secara atomik, restart service, health check.
- Jika gagal, restore binary sebelumnya; tangani migration dengan prosedur kompatibilitas/restore yang telah diuji.

## 10. Uninstall
`uninstall.sh` default hanya menghapus service, binary, helper, sudoers allowlist, dan konfigurasi Nginx milik ARVEDEPLOY (dashboard vhost, include snippet, dan site `proj_*.conf` di `/etc/nginx/arvedeploy.d`). Data PostgreSQL, backup, release aplikasi, state/cache, dan konfigurasi `/etc/arvedeploy` dipertahankan kecuali operator secara eksplisit memilih `--purge-data` dan mengonfirmasi daftar path yang akan dihapus. Uninstaller menjalankan `nginx -t` sebelum reload dan tidak menghapus default site atau vhost lain.

## 11. Port default
- TCP 80/443: Nginx.
- PostgreSQL: localhost/private only.
- API: localhost/private only di belakang Nginx.
- SSH: port yang sudah dikonfigurasi operator; jangan mengasumsikan 22.

## 12. Validasi pasca-instalasi
- `systemctl is-active arvedeploy-api` dan worker.
- `nginx -t` dan status Nginx.
- PostgreSQL menerima koneksi lokal dengan role aplikasi.
- `/healthz` API sukses.
- Dashboard dapat diakses via IP dan domain yang dikonfigurasi.
- TLS valid hanya jika sertifikat benar-benar terbit.
- Tidak ada port database/API internal yang terbuka publik.
- `arvedeploy-runtime` dan `arvedeploy-build` terpasang di `/usr/local/sbin`
  dan hanya dapat dijalankan oleh user `arvedeploy` lewat sudo dengan argumen
  tervalidasi.
- `/var/lib/arvedeploy/builds` ada, dimiliki `arvedeploy:arvedeploy-apps`,
  mode setgid `2770`.
- `/etc/nginx/arvedeploy.d` ada, dimiliki `arvedeploy:arvedeploy`, mode `0750`,
  dan `/etc/nginx/conf.d/arvedeploy-sites.conf` meng-include
  `/etc/nginx/arvedeploy.d/*.conf`.
- Toolchain `go` dan `npm` dapat dieksekusi dari PATH helper build
  (`/opt/arvedeploy-toolchain/{go,node}/bin` atau toolchain sistem yang
  memenuhi syarat).
- Deploy pertama (`react-static` dari source/artifact dan `go-binary`)
  menghasilkan unit `arvedeploy-app-*` dengan `DynamicUser=yes`,
  `SupplementaryGroups=arvedeploy-app-<key>`, `ReadOnlyPaths` untuk release,
  dan batas cgroup aktif.
- Aplikasi tidak dapat membaca `/etc/arvedeploy/arvedeploy.env` atau release
  project lain.
- Build dari source tidak dapat menulis di luar workspace build dan tidak dapat
  membaca environment control plane.
- `--domain` divalidasi sebagai hostname sebelum perubahan apa pun; nilai tidak
  valid ditolak bahkan pada `--dry-run`.
- `ARVEDEPLOY_RUNTIME_MODE=systemd` disetel installer. Jangan mengubah ke
  `process` pada host native; bila terpaksa (container), set
  `ARVEDEPLOY_ALLOW_PROCESS_RUNTIME=1` dan pahami risikonya.
