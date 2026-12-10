# Installation

Dokumen ini adalah pintu masuk operasional untuk memasang ARVEDEPLOY. Desain
lengkap installer, opsi CLI, dan perilaku idempotensi ada di
[docs/INSTALL.md](docs/INSTALL.md).

> Status: installer sudah diuji dengan `--dry-run` di workspace ini, tetapi
> belum dijalankan end-to-end di VM Ubuntu bersih. Jalankan dan validasi di
> staging sebelum produksi.

## Prasyarat

- Ubuntu Server 22.04/24.04 LTS 64-bit.
- Baseline 1 vCPU, RAM 2 GB, disk 40 GB.
- Akses root/sudo dan koneksi internet.
- DNS A/AAAA mengarah ke VPS bila memakai SSL otomatis.
- Port 80/443 bebas, atau Nginx yang ada tidak memakai domain yang sama.

## 1. Preflight tanpa perubahan

```bash
curl -fsSL https://raw.githubusercontent.com/Ardiputra614/ARVEDEPLOY/main/scripts/install.sh \
  | bash -s -- --dry-run --domain panel.example.com
```

`--dry-run` hanya membaca host dan mencetak rencana. Perintah ini tidak membuat
user, direktori, database, unit systemd, atau konfigurasi Nginx.

Dari repository lokal:

```bash
bash scripts/install.sh --dry-run --domain panel.example.com \
  --admin-email admin@example.com --acme-email admin@example.com
```

## 2. Instalasi

```bash
curl -fsSL https://raw.githubusercontent.com/Ardiputra614/ARVEDEPLOY/main/scripts/install.sh \
  | sudo bash -s -- \
      --domain panel.example.com \
      --admin-email admin@example.com \
      --acme-email admin@example.com
```

Opsi penting:

| Opsi | Keterangan |
|---|---|
| `--domain HOST` | Domain dashboard dan origin canonical. |
| `--access both\|domain\|ip` | Mode akses dashboard. |
| `--ssl auto\|manual\|off` | Penerbitan sertifikat. |
| `--admin-email EMAIL` | Akun owner pertama. |
| `--admin-password PASS` | Opsional; tanpa ini installer membuat password acak. |
| `--non-interactive` | Tanpa prompt; semua nilai harus diberikan lewat argumen. |
| `--skip-toolchain` | Tidak mengunduh Go/Node; source build gagal sampai toolchain dipasang. |
| `--yes` | Menyetujui prompt non-destruktif; tidak melewati pemeriksaan keamanan. |

Installer akan:

1. Memeriksa OS, arsitektur, disk, RAM, port, DNS, dan instalasi lama.
2. Membuat user sistem `arvedeploy` tanpa shell login.
3. Memasang Nginx, PostgreSQL, Certbot (bila SSL otomatis), dan utilitas dasar.
4. Membuat database control plane dan menjalankan migration 001–004 secara
   idempotent.
5. Memasang API, worker, dashboard, helper `arvedeploy-runtime`,
   `arvedeploy-build`, `arvedeploy-certbot`, dan allowlist sudoers.
6. Membuat `/etc/arvedeploy/arvedeploy.env` mode `0600` dengan secret acak.
7. Menulis vhost dashboard dan include `/etc/nginx/arvedeploy.d/*.conf`.
8. Menjalankan `nginx -t`, reload Nginx, start service, dan health check.

Installer tidak menghapus database, release, atau vhost milik aplikasi lain.
Konfigurasi ARVEDEPLOY yang sudah ada di-backup sebelum ditimpa.

## 3. Verifikasi pasca-instalasi

```bash
systemctl status arvedeploy-api arvedeploy-worker nginx postgresql
curl -fsS http://127.0.0.1:8080/healthz
sudo nginx -t
sudo journalctl -u arvedeploy-api -u arvedeploy-worker --since "10 min ago"
```

Buka dashboard, login sebagai owner, lalu:

1. Hubungkan GitHub (Settings → GitHub) bila memakai source build.
2. Buat project `react-static` atau `go-binary`.
3. Tambahkan domain dan terbitkan SSL.
4. Deploy satu commit, cek health, lalu uji rollback.

## 4. Upgrade dan uninstall

- Upgrade: jalankan ulang installer yang sama. Lihat
  [docs/UPGRADE.md](docs/UPGRADE.md).
- Backup/restore: lihat [docs/BACKUP_RESTORE.md](docs/BACKUP_RESTORE.md).
- Uninstall: `sudo bash scripts/uninstall.sh` mempertahankan database, release,
  dan backup. `--purge-data` menghapus data secara eksplisit setelah konfirmasi.

## 5. Batasan yang belum diuji

- Aktivasi `DynamicUser`, cgroup, dan `ReadOnlyPaths` di systemd nyata.
- Reload Nginx dengan include directory baru pada host yang sudah punya vhost
  lain.
- Penerbitan/renewal Certbot melalui wrapper sudo.
- Reboot dan pemulihan runtime.
- Deployment/rollback `react-static` dan `go-binary` end-to-end.

Prosedur validasi host ada di [TEST_REPORT.md](TEST_REPORT.md) dan
[FINAL_IMPROVEMENT_REPORT.md](FINAL_IMPROVEMENT_REPORT.md).
