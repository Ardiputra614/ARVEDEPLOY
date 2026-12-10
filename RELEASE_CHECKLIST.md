# ARVEDEPLOY Release Checklist (Draft)

Status: **NOT READY**

## Security
- [x] Default admin credential hardcoded dihapus.
- [x] Master key wajib eksplisit (bukan zero-key default) dan diteruskan ke worker.
- [x] Artifact upload butuh auth + RBAC sebelum project lookup.
- [x] Trusted proxy handling untuk XFF/rate limit.
- [x] Session store-backed (token hash) ada; perlu verifikasi Postgres end-to-end.
- [x] Docker Compose tidak lagi memakai default password dan tidak me-mount `docker.sock`; stack belum production-ready.
- [x] Env proses aplikasi disanitasi (tidak mewarisi secret control plane).
- [x] Domain delete/TLS/releases/audit endpoint memakai permission spesifik.
- [ ] Semua endpoint sensitif diaudit dan diauthorize secara menyeluruh.
- [ ] Security regression tests lengkap.

## Deployment Engine
- [x] Worker fail-closed untuk preset yang belum didukung (tidak sukses palsu).
- [x] Static release materialization/symlink path ada.
- [x] Preset yang belum didukung tidak mengklaim rollback/sukses.
- [x] Rollback static memvalidasi release path sebelum switch symlink.
- [x] Runtime `go-binary` (start/port/health/nginx switch/rollback) ada dan lulus unit test.
- [x] Job lease recovery + dead-letter untuk worker crash.
- [x] Traffic revert/clear saat switch/verifikasi gagal.
- [x] SSE log streaming live + heartbeat + terminal close.
- [x] TLS automation certbot webroot + status/expiry domain.
- [ ] Runtime `go-container`/`nextjs-node`/`go-react-embedded`.
- [ ] End-to-end deploy/rollback (static + `go-binary`) diuji di host.
- [ ] systemd/cgroup limit, graceful drain, dan zero-downtime native.

## GitHub Integration
- [ ] GitHub App install/connect/repo picker.
- [ ] Token terenkripsi + scoped.
- [ ] Webhook signature/event/repo/branch/idempotency diuji penuh.

## Platform/Ops
- [x] Installer membangun backend/dashboard atau memakai `bin/`/`dist` prebuilt, dengan cek Go 1.22+/Node 18+.
- [x] Migration dibaca lewat stdin sehingga tidak gagal sebagai user `postgres`.
- [x] systemd `KillMode=process`, akses sudo nginx/certbot, dan uninstaller membersihkan proses native.
- [x] CI menjalankan `go test ./...`, `gofmt`, `bash -n`, `tsc --noEmit`, dan build dashboard.
- [ ] Installer end-to-end di host bersih.
- [ ] Migration tests pada Postgres nyata.
- [ ] Backup/restore verification.
- [ ] Monitoring/limits/retention load test.

## Docs
- [x] CODE_REVIEW.md
- [x] ARCHITECTURE.md
- [x] IMPLEMENTATION_PLAN.md
- [x] IMPLEMENTATION_STATUS.md
- [x] TEST_REPORT.md
- [ ] INSTALLATION.md final (selaras implementasi)
- [ ] SECURITY_REVIEW.md final (draft tersedia)
- [ ] DEPLOYMENT_ENGINE.md final (draft tersedia)
- [ ] GITHUB_INTEGRATION.md
