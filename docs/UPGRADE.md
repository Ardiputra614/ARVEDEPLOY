# Upgrade dan Rollback

Dokumen ini menjelaskan upgrade ARVEDEPLOY yang aman dan dapat diulang. Semua
perintah dijalankan di host staging/Produksi oleh operator dengan akses sudo.
Jangan menjalankan prosedur ini dari sesi agen otomatis tanpa persetujuan.

## Prinsip

- Installer bersifat idempotent: menjalankan ulang installer yang sama adalah
  jalur upgrade yang didukung.
- Konfigurasi lama di-backup sebelum ditimpa.
- Database dan release aplikasi tidak dihapus saat upgrade.
- Migration harus kompatibel dengan versi lama selama jendela upgrade. Untuk
  perubahan destruktif, gunakan pola expand/contract dan backup terverifikasi.
- Jangan menyalin file konfigurasi dari branch `main` secara manual ke host;
  gunakan installer agar permission, sudoers, dan migration ikut diperbarui.

## 1. Pra-upgrade

```bash
# Catat versi dan status saat ini
systemctl status arvedeploy-api arvedeploy-worker nginx postgresql
curl -fsS http://127.0.0.1:8080/healthz

# Backup terenkripsi metadata + konfigurasi
sudo ARVEDEPLOY_BACKUP_PASSPHRASE='passphrase-kuat' bash scripts/backup.sh
```

Pastikan backup selesai dan file `.tar.gz.enc` ada. Backup ini mencakup metadata
PostgreSQL, `/etc/arvedeploy`, dan daftar release aktif; **artifact/release
aplikasi tidak ikut di-backup**. Lihat
[BACKUP_RESTORE.md](BACKUP_RESTORE.md).

Cek disk dan migration yang akan berjalan:

```bash
df -h / /var
ls migrations/
```

## 2. Dry-run versi baru

```bash
curl -fsSL https://raw.githubusercontent.com/Ardiputra614/ARVEDEPLOY/main/scripts/install.sh \
  | bash -s -- --dry-run --domain panel.example.com
```

Dry-run harus menunjukkan instalasi lama terdeteksi, port yang dipakai, dan file
yang akan ditulis. Dry-run tidak boleh mengubah host.

## 3. Jalankan upgrade

```bash
curl -fsSL https://raw.githubusercontent.com/Ardiputra614/ARVEDEPLOY/main/scripts/install.sh \
  | sudo bash -s -- --domain panel.example.com
```

Installer akan:

1. Mem-backup `/etc/arvedeploy/arvedeploy.env` dengan suffix timestamp.
2. Memasang dependency dan binary/dashboard versi baru.
3. Menjalankan migration `migrations/*.sql` dengan `ON_ERROR_STOP=1`.
4. Mempertahankan password database yang ada; kredensial tidak dirotasi diam-diam.
5. Memperbarui unit systemd, helper, sudoers, dan include Nginx.
6. Menjalankan `nginx -t`, reload, restart service, dan health check.

Jika satu langkah gagal, installer berhenti. Jangan langsung menghapus state;
baca log installer dan `journalctl`, lalu gunakan prosedur restore bila perlu.

## 4. Verifikasi pasca-upgrade

```bash
systemctl status arvedeploy-api arvedeploy-worker nginx
curl -fsS http://127.0.0.1:8080/healthz
sudo nginx -t

# Sebagai user arvedeploy, helper harus tetap menolak argumen di luar allowlist
sudo -u arvedeploy sudo -n /usr/local/sbin/arvedeploy-runtime start ../../etc/passwd x 2>&1

# Cek migration
sudo -u postgres psql -d arvedeploy -c 'SELECT version FROM schema_migrations ORDER BY version;'
```

Lalu uji di dashboard:

1. Deploy satu project `react-static` dan satu `go-binary`.
2. Pastikan health check lulus dan traffic berpindah.
3. Rollback ke release sebelumnya.
4. Cek log API/worker tidak memuat token, DSN, atau master key.

## 5. Rollback aplikasi

Rollback aplikasi dilakukan dari dashboard atau API:

```text
POST /api/v1/deployments/{id}/rollback
```

Rollback hanya mengaktifkan kembali release yang sudah ada dan lolos health
check. Rollback tidak menghapus release yang gagal.

## 6. Rollback upgrade control plane

Bila upgrade control plane gagal dan service tidak dapat pulih:

1. Hentikan API/worker agar tidak menulis state baru.
2. Restore metadata dan konfigurasi dari backup terenkripsi.
3. Pasang kembali binary/dashboard versi sebelumnya dari rilis yang tersimpan.
4. Jalankan `nginx -t`, start service, dan health check.
5. Verifikasi login, daftar project, dan satu deployment.

Restore database menimpa metadata control plane. Pastikan backup yang dipakai
adalah backup sebelum upgrade. Prosedur lengkap ada di
[BACKUP_RESTORE.md](BACKUP_RESTORE.md).

## 7. Yang belum diuji

- Upgrade end-to-end di VM staging dengan data dan vhost existing.
- Migration dari versi produksi nyata.
- Rollback control plane setelah migration destruktif.
- Reboot di tengah/after upgrade.

Tes ini wajib dilakukan di staging sebelum upgrade produksi.
