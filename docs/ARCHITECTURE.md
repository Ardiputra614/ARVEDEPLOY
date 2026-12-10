# ARVEDEPLOY Architecture

## 1. Prinsip
Control plane berjalan sebagai layanan Linux native agar overhead tetap rendah.
Source build dan runtime aplikasi diisolasi dengan systemd transient unit,
sandbox filesystem, dan cgroup limit. Tidak ada container atau Docker socket
yang diwajibkan.

## 2. Diagram komponen
```text
GitHub push / manual deploy
   |
   v
Nginx -> ARVEDEPLOY API -> PostgreSQL job queue
                         |
                         v
                  Deployment worker
                         |
          +--------------+--------------+
          |                             |
          v                             v
  artifact upload                arvedeploy-build (sudo)
  (CI eksternal)                        |
          |                     checkout commit + build
          |                     sebagai arvedeploy-apps
          |                             |
          +--------------+--------------+
                         v
              staging + manifest + SHA-256
                         |
              release materialization
                         |
                  health check
                         |
                  Nginx traffic switch
                         |
                    application

Browser -> Nginx -> Dashboard static / API
```

## 3. Native vs Docker
| Komponen | Mode | Alasan |
|---|---|---|
| Nginx | Native | Proxy/static, efisien dan mudah dikelola |
| PostgreSQL metadata | Native | Satu instance untuk control plane |
| API/worker Go | systemd | Overhead rendah, restart terkontrol |
| Dashboard | Static via Nginx | Tidak perlu Node saat runtime |
| Go project | Native (`DynamicUser` + group per project) | systemd transient unit + cgroup limit + sandbox |
| React SPA | Static | Tidak perlu process per project |
| Source build | systemd transient (`arvedeploy-apps`) | Kode repo tidak berjalan sebagai worker/root |
| Next.js | Tidak didukung | Ditolak eksplisit sampai runtime/isolasi teruji |
| Terminal | Belum tersedia | Jangan tampilkan sebagai fitur aktif |

## 4. Network boundaries
- Public ingress hanya 80/443 (dan SSH yang dikendalikan operator).
- PostgreSQL bind ke localhost/private socket; tidak diekspos publik.
- API internal bind localhost di belakang Nginx.
- Runtime aplikasi bind ke localhost; Nginx menjadi ingress.
- Build dan runtime tidak mendapat akses ke control-plane network, metadata DB,
  Docker socket, atau host service.

### 4.1 Isolasi runtime native
Worker tidak mengeksekusi artifact secara langsung. Worker memanggil helper
`arvedeploy-runtime` lewat sudo; helper memvalidasi unit, path, port,
entrypoint, dan environment file, lalu membuat transient systemd unit dengan:

- `DynamicUser=yes` (UID transient per aplikasi) dan `SupplementaryGroups=<group project>`;
  tidak ada user/group bersama `arvedeploy-apps` untuk runtime;
- group per project `arvedeploy-app-<key>`; release `0750`/`0640`, hanya group
  project tersebut yang dapat membacanya;
- release code `ReadOnlyPaths`; state/cache per project
  `/var/lib/arvedeploy/apps/<key>` dan `/var/cache/arvedeploy/apps/<key>`
  (owner `root:<group project>`, mode `0770`) lewat `ReadWritePaths`;
- `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`,
  `PrivateTmp=yes`;
- `ProtectKernelTunables`, `ProtectKernelModules`, `ProtectControlGroups`,
  `RestrictSUIDSGID`, `CapabilityBoundingSet=`, `RestrictNamespaces`,
  `PrivateDevices`, `PrivateIPC`;
- `MemoryMax=256M`, `CPUQuota=80%`, `TasksMax=64`, `Restart=on-failure`.

Environment aplikasi berada di file mode `0600` di luar release directory.
Control-plane env (`/etc/arvedeploy/arvedeploy.env`) dan secret tidak pernah
diwariskan. Aset static `react-static` sengaja world-readable karena disajikan
Nginx.

### 4.2 Isolasi build dari source
Worker memanggil `arvedeploy-build` lewat sudo. Helper hanya menerima perintah
`resolve`, `checkout`, `run`, dan `cleanup` dengan argumen tervalidasi:

- URL hanya `https://github.com/<owner>/<repo>.git`;
- branch dan SHA divalidasi; checkout diverifikasi cocok dengan SHA;
- workspace harus di bawah `/var/lib/arvedeploy/builds`;
- output dir dan build target harus path relatif yang aman;
- preset hanya `react-static` dan `go-binary` dengan perintah tetap.

Checkout dan build berjalan sebagai `arvedeploy-apps` dalam transient systemd
unit dengan `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`,
`PrivateTmp`, `ReadWritePaths` hanya workspace, `MemoryMax=1G`,
`CPUQuota=200%`, `TasksMax=256`, dan `RuntimeMaxSec=1200`. Token GitHub
diteruskan lewat environment config git, bukan argumen proses, dan file token
dihapus setelah checkout.

## 5. Project lifecycle
`created -> configured -> ready -> deploying -> active`
Deployment baru berjalan paralel sebagai candidate hanya bila resource
memungkinkan. Status akhir: `succeeded`, `failed`, `cancelled`, atau
`rolled_back`.
Project dapat `paused`, `archived`, atau `degraded` tanpa menghapus release dan
data.

## 6. Resource model untuk VPS 2 GB
- Sisihkan RAM untuk OS, database, Nginx, control plane, dan cache filesystem.
- Batasi satu pekerjaan deployment apply pada satu waktu.
- Source build memakai cgroup terpisah (`MemoryMax=1G`, `CPUQuota=200%`,
  `TasksMax=256`) dan timeout 20 menit.
- Setiap aplikasi native dibatasi 256 MB RAM, 80% CPU, dan 64 task oleh cgroup.
- Terminal sandbox belum tersedia dan tidak boleh ditampilkan sebagai fitur
  aktif.
- Admission control menolak deployment saat resource tidak cukup.

## 7. Availability and rollback
React static: release directory baru lalu atomic symlink switch. Go binary:
candidate systemd unit dan health check jika resource cukup. Jika kandidat
gagal, trafik tetap pada versi lama. Rollback aplikasi tidak otomatis
membatalkan migrasi database; gunakan expand/contract migration dan prosedur
restore terpisah.

## 8. Failure domains
- GitHub outage: source build baru tertunda; aplikasi aktif tetap berjalan.
- Build gagal: deployment FAILED, release aktif dipertahankan, log build
  dibatasi dan dicatat pada deployment.
- Artifact invalid: ditolak sebelum ekstraksi.
- Disk penuh: hentikan deployment baru, pertahankan release aktif.
- PostgreSQL metadata unavailable: control plane degraded; aplikasi yang sudah
  berjalan harus tetap hidup.
- SSL issuance gagal: domain tetap HTTP atau status pending; jangan mengklaim
  HTTPS aktif.
- Toolchain hilang/rusak: source build gagal eksplisit; artifact upload tetap
  dapat dipakai.
