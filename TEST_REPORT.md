# ARVEDEPLOY Test Report

Tanggal: 2026-12-06

Lingkungan: workspace lokal (Linux Mint 21.3), PostgreSQL 14 sementara di `/tmp/opencode/pgtest` (port 55432). Tidak ada test ke host produksi.

## 1. Dijalankan dan lulus

### Backend
```bash
cd backend
gofmt -l .            # bersih di luar vendor/
go vet ./...          # lulus
go build ./...        # lulus
go test -count=1 ./... # lulus semua paket
go test -race ./...   # lulus semua paket (termasuk internal/api dan internal/crypto)
```

Paket lulus:
- `cmd/arvedeploy-api`, `cmd/arvedeploy-worker`
- `internal/acme`, `internal/api`, `internal/artifact`, `internal/build`,
  `internal/config`, `internal/crypto`, `internal/nginx`, `internal/rbac`,
  `internal/runtime`, `internal/store`, `internal/traffic`, `internal/worker`

Tidak ada test file: `internal/admission`, `internal/github`, `internal/models`
(tidak dianggap gagal).

### PostgreSQL integration (instance sementara)
```bash
/usr/lib/postgresql/14/bin/initdb -D /tmp/opencode/pgtest -U postgres --auth=trust
/usr/lib/postgresql/14/bin/pg_ctl -D /tmp/opencode/pgtest \
  -o "-p 55432 -k /tmp/opencode/pgtest -c listen_addresses=127.0.0.1" start
createdb -h 127.0.0.1 -p 55432 -U postgres arvedeploy_test

cd backend
ARVEDEPLOY_TEST_POSTGRES_DSN='postgres://postgres@127.0.0.1:55432/arvedeploy_test?sslmode=disable' \
  go test -count=1 -v -run 'TestPostgres' ./internal/store/...
```

Hasil: **7/7 PASS**
- `TestPostgresMigrationsFromEmptyAndUpgrade`
- `TestPostgresTenantScoping`
- `TestPostgresSessionPersistence`
- `TestPostgresGitHubConnection`
- `TestPostgresJobLeaseAndRecovery`
- `TestPostgresSetActiveReleaseIsAtomic`
- `TestPostgresDatabaseFailureIsReported`

Catatan: setiap test membuat schema sendiri dan menghapusnya; tidak menyentuh tabel existing.

### Frontend
```bash
cd dashboard
npx tsc --noEmit   # lulus
npm run build      # lulus (vite, 32 modul)
```

### Script dan installer
```bash
for f in scripts/*.sh; do bash -n "$f"; done
for f in scripts/arvedeploy-certbot scripts/arvedeploy-runtime scripts/arvedeploy-build; do sh -n "$f"; done
bash scripts/install.sh --dry-run --domain panel.example.com --admin-email ci@example.com
bash scripts/install.sh --dry-run --skip-toolchain --domain panel.example.com --admin-email ci@example.com
```
Hasil: sintaks lulus; kedua dry-run menampilkan rencana dan keluar tanpa perubahan host.

### Regression test tambahan
- `TestParseAndValidateManifestRejectsUnsupportedPreset` memastikan manifest hanya menerima
  `react-static` dan `go-binary`; `go-container`, `nextjs-node`, dan
  `go-react-embedded` ditolak dengan `ErrInvalidManifest`.
- `TestProjectBuildSettingsValidation` memastikan API pembuatan project menolak ketiga
  preset yang belum didukung, bukan hanya menolaknya saat deploy.
- `handleUploadArtifact` membatasi body multipart (`MaxBytesReader`), ukuran field
  manifest (64 KiB), memakai `maxMultipartMemory` 8 MiB, dan membersihkan temp file
  dengan `MultipartForm.RemoveAll()`.

## 2. Test yang gagal saat pertama dijalankan (lalu diperbaiki)

| Test | Kegagalan | Perbaikan |
|---|---|---|
| `TestPostgresTenantScoping` | `release_id=''` melanggar FK `deployments_release_id_fkey`. | `nullIfEmpty` pada insert/update deployment. |
| `TestPostgresMigrationsFromEmptyAndUpgrade` | Hanya 3 versi migrasi; 004 tidak tercatat. | Tambah `INSERT INTO schema_migrations (version) VALUES (4)`. |
| `TestPostgresJobLeaseAndRecovery` | Deployment tetap `QUEUED` setelah lease habis. | Commit recovery walau tidak ada job kandidat. |
| `TestPostgresJobLeaseAndRecovery` (asumsi test) | Test mengira job project lain tidak boleh diambil. | Test diperbaiki agar sesuai perilaku queue yang benar. |

Tidak ada test yang dihapus atau validasi yang dilemahkan.

## 3. Tidak dijalankan / tidak dapat dijalankan

- **Host E2E** di VM staging bersih:
  - systemd `DynamicUser`, group per project, `ReadOnlyPaths`, cgroup limit;
  - `nginx -t` + reload nyata dengan include dir baru;
  - certbot issuance/renewal;
  - sudo boundary sebagai user `arvedeploy`;
  - reboot server dan pemulihan runtime;
  - deploy/rollback `react-static` dan `go-binary`.
- **Benchmark** 1 vCPU/2 GB (tidak boleh di host produksi).
- **Zero-downtime** dengan traffic nyata.
- **Backup/restore** end-to-end.
- **GitHub nyata** (private repo, token rotation).
- **Docker Compose config**: daemon Docker tidak dapat diakses di lingkungan ini.
- **Installer/uninstaller di VM bersih**: hanya dry-run yang dijalankan.

## 4. Perintah host E2E yang direkomendasikan (staging)

```bash
# Setelah install di VM staging
systemctl show arvedeploy-app-<unit> -p DynamicUser -p SupplementaryGroups \
  -p ReadOnlyPaths -p ReadWritePaths -p MemoryMax -p CPUQuota -p TasksMax

# Sebagai user arvedeploy: helper harus menolak argumen di luar allowlist
sudo -u arvedeploy sudo -n /usr/local/sbin/arvedeploy-runtime start ../../etc/passwd ...
# Aplikasi tidak boleh membaca secret control plane
sudo -u arvedeploy cat /etc/arvedeploy/arvedeploy.env   # harus ditolak

# Nginx dan certbot
nginx -t && systemctl reload nginx
certbot renew --dry-run

# Reboot dan verifikasi pemulihan
reboot
systemctl is-active arvedeploy-api arvedeploy-worker nginx
```

## 5. Kesimpulan

- Implementasi dan unit/integration test: **lulus**.
- Host E2E, benchmark, dan zero-downtime: **belum terbukti**.
- Rekomendasi: lanjut ke staging, bukan langsung produksi.
