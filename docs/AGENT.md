# Coding Agent Instructions — ARVEDEPLOY

Dokumen ini memberi batasan untuk AI coding agent dan kontributor otomatis. Instruksi ini tidak menggantikan review manusia.

## 1. Konteks produk
ARVEDEPLOY adalah control plane deployment self-hosted dengan arsitektur hybrid. Target baseline VPS 1 vCPU / 2 GB RAM / 40 GB SSD. GitHub Actions adalah builder default; VPS menerima artifact.

## 2. Keputusan yang wajib dipertahankan
- Dashboard access mode default `both` (IP + domain).
- SSL mode default `auto`; Let's Encrypt hanya untuk domain yang valid.
- Nginx, PostgreSQL metadata, API/worker Go, dan dashboard static native.
- Docker opsional untuk runtime tertentu; terminal sandbox ditunda ke fase lanjutan.
- Terminal hanya per project; tidak ada host shell untuk developer.
- Build concurrency VPS default 0; deployment apply concurrency global 1.
- Cloudflare opsional.
- Tidak ada fixed project-count promise; resource admission control menentukan kapasitas.
- Deployment gagal tidak mengganti release aktif.

## 3. Aturan keselamatan coding
- Jangan pernah menambahkan endpoint arbitrary host command execution.
- Jangan mount Docker socket ke aplikasi atau sandbox.
- Jangan menjalankan artifact/repository script sebagai root.
- Jangan menaruh secret dalam source, test fixture, log, atau dokumentasi contoh yang menyerupai credential aktif.
- Jangan menurunkan validasi TLS, webhook signature, authorization, atau sandbox isolation demi mempermudah test.
- Semua perubahan Nginx harus menggunakan template aman, `nginx -t`, dan rollback.
- Semua file/path berasal dari user harus dinormalisasi dan dibatasi ke root project yang sah.

## 4. Cara bekerja
1. Baca PRD, SPEC, ARCHITECTURE, SECURITY sebelum mengubah komponen inti.
2. Identifikasi acceptance criteria yang terdampak.
3. Buat perubahan kecil dan teruji.
4. Tambahkan unit/integration test untuk jalur sukses dan gagal.
5. Jalankan formatter, linter, test, dan security checks.
6. Perbarui dokumentasi dan migration bila kontrak berubah.
7. Laporkan file berubah, perintah test, hasil, dan risiko yang belum terselesaikan.

## 5. Backend Go
- Gunakan context cancellation, timeout, structured logging, dan error wrapping.
- Jangan membuat goroutine tanpa lifecycle/stop mechanism.
- Gunakan parameterized SQL.
- Transaksi DB harus singkat; jangan menahan row lock selama download/build/health check.
- Authorization dilakukan di service layer, bukan hanya handler.
- Semua job idempotent dan memiliki lease/timeout.

## 6. Frontend
- Jangan menganggap UI permission sebagai security boundary.
- Hindari menyimpan access token jangka panjang di localStorage.
- Tampilkan status deployment dan error yang aman tanpa membocorkan secret.
- Semua aksi destructive membutuhkan konfirmasi yang jelas.

## 7. Testing minimum
- RBAC lintas project.
- Webhook signature invalid/replay/wrong branch.
- Artifact digest mismatch/path traversal/symlink escape.
- Health check gagal dan rollback otomatis.
- Disk/RAM admission rejection.
- Terminal cross-project access denied (saat fitur terminal dikerjakan).
- Sandbox tidak bisa akses Docker socket/host paths.
- Installer rerun/upgrade/failure recovery.
- SSL pending/valid/renewal failure.

## 8. Definition of done
Fitur belum selesai hanya karena compile. Harus ada test, dokumentasi, observability, permission review, failure handling, dan bukti hasil uji. Jangan menyatakan production-ready tanpa pengujian pada lingkungan target.
